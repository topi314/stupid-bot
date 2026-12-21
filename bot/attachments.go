package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// Discord's attachment links expire, so the bot keeps its own copy of the files of the messages notes and issues are
// made from. They are saved in Storage.Path, named by their attachment id.

const (
	// pendingAttachmentAge is how long the attachments of a message are kept while its Create Note or Create Issue form
	// is open. The bot can't fetch the message again, since it isn't in the servers it is used in.
	pendingAttachmentAge = 15 * time.Minute
	// maxAttachmentSize is the biggest file that is saved.
	maxAttachmentSize = 100 << 20
)

type pendingAttachments struct {
	attachments []discord.Attachment
	expires     time.Time
}

type attachmentStore struct {
	mu      sync.Mutex
	pending map[snowflake.ID]pendingAttachments
	client  *http.Client
}

func newAttachmentStore() *attachmentStore {
	return &attachmentStore{
		pending: map[snowflake.ID]pendingAttachments{},
		client:  &http.Client{Timeout: 5 * time.Minute},
	}
}

// RememberAttachments keeps the attachments of a message until its form is sent, see TakeAttachments.
func (b *Bot) RememberAttachments(messageID snowflake.ID, attachments []discord.Attachment) {
	if len(attachments) == 0 {
		return
	}
	b.attachments.mu.Lock()
	defer b.attachments.mu.Unlock()

	now := time.Now()
	for id, pending := range b.attachments.pending {
		if now.After(pending.expires) {
			delete(b.attachments.pending, id)
		}
	}
	b.attachments.pending[messageID] = pendingAttachments{attachments: attachments, expires: now.Add(pendingAttachmentAge)}
}

// TakeAttachments returns the attachments remembered for a message and forgets them.
func (b *Bot) TakeAttachments(messageID snowflake.ID) []discord.Attachment {
	b.attachments.mu.Lock()
	defer b.attachments.mu.Unlock()

	pending, ok := b.attachments.pending[messageID]
	delete(b.attachments.pending, messageID)
	if !ok || time.Now().After(pending.expires) {
		return nil
	}
	return pending.attachments
}

// SaveAttachments downloads the attachments and saves them for a note or an issue. It returns how many it saved and
// the names of the files it couldn't save.
func (b *Bot) SaveAttachments(ctx context.Context, noteID *int64, issueID *int64, attachments []discord.Attachment) (int, []string) {
	var (
		saved  int
		failed []string
	)
	for _, attachment := range attachments {
		if err := b.saveAttachment(ctx, noteID, issueID, attachment); err != nil {
			slog.WarnContext(ctx, "failed to save attachment", slog.String("filename", attachment.Filename), tint.Err(err))
			failed = append(failed, attachment.Filename)
			continue
		}
		saved++
	}
	return saved, failed
}

func (b *Bot) saveAttachment(ctx context.Context, noteID *int64, issueID *int64, attachment discord.Attachment) error {
	if attachment.Size > maxAttachmentSize {
		return fmt.Errorf("file is bigger than %d MB", maxAttachmentSize>>20)
	}

	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, attachment.URL, nil)
	if err != nil {
		return err
	}
	rs, err := b.attachments.client.Do(rq)
	if err != nil {
		return fmt.Errorf("failed to download: %w", err)
	}
	defer func() {
		_ = rs.Body.Close()
	}()
	if rs.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download: status %d", rs.StatusCode)
	}

	// Download next to where the file goes, and only move it there once it has a row.
	tmp, err := os.CreateTemp(b.Config.Storage.Path, "download-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	size, err := io.Copy(tmp, io.LimitReader(rs.Body, maxAttachmentSize+1))
	if err != nil {
		return fmt.Errorf("failed to download: %w", err)
	}
	if size > maxAttachmentSize {
		return fmt.Errorf("file is bigger than %d MB", maxAttachmentSize>>20)
	}
	if err = tmp.Close(); err != nil {
		return err
	}

	contentType := "application/octet-stream"
	if attachment.ContentType != nil && *attachment.ContentType != "" {
		contentType = *attachment.ContentType
	}
	row, err := b.Database.CreateAttachment(ctx, dbsqlc.CreateAttachmentParams{
		NoteID:      noteID,
		IssueID:     issueID,
		Filename:    attachment.Filename,
		ContentType: contentType,
		Size:        size,
		Width:       int32Ptr(attachment.Width),
		Height:      int32Ptr(attachment.Height),
	})
	if err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), b.attachmentPath(row.ID)); err != nil {
		_ = b.Database.DeleteAttachment(ctx, row.ID)
		return err
	}
	return nil
}

func (b *Bot) attachmentPath(id int64) string {
	return filepath.Join(b.Config.Storage.Path, strconv.FormatInt(id, 10))
}

// OpenAttachment opens the file of an attachment.
func (b *Bot) OpenAttachment(id int64) (*os.File, error) {
	return os.Open(b.attachmentPath(id))
}

// DeleteAttachmentFiles removes the files of attachments whose rows are gone, like after deleting their note.
func (b *Bot) DeleteAttachmentFiles(attachments []dbsqlc.Attachment) {
	for _, attachment := range attachments {
		if err := os.Remove(b.attachmentPath(attachment.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("failed to delete attachment file", slog.Int64("attachment_id", attachment.ID), tint.Err(err))
		}
	}
}

func int32Ptr(i *int) *int32 {
	if i == nil {
		return nil
	}
	v := int32(*i)
	return &v
}
