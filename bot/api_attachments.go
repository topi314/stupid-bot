package bot

import (
	"errors"
	"mime"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

type attachmentResponse struct {
	ID          int64  `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	Width       *int32 `json:"width"`
	Height      *int32 `json:"height"`
}

func newAttachmentResponse(attachment dbsqlc.Attachment) attachmentResponse {
	return attachmentResponse{
		ID:          attachment.ID,
		Filename:    attachment.Filename,
		ContentType: attachment.ContentType,
		Size:        attachment.Size,
		Width:       attachment.Width,
		Height:      attachment.Height,
	}
}

// attachmentsBy groups attachments by their note or issue.
func attachmentsBy(attachments []dbsqlc.Attachment, owner func(dbsqlc.Attachment) *int64) map[int64][]attachmentResponse {
	grouped := map[int64][]attachmentResponse{}
	for _, attachment := range attachments {
		if id := owner(attachment); id != nil {
			grouped[*id] = append(grouped[*id], newAttachmentResponse(attachment))
		}
	}
	return grouped
}

// inlineTypes are shown in the browser, everything else is downloaded.
var inlineTypes = []string{"image/", "video/", "audio/", "text/plain", "application/pdf"}

func (b *Bot) handleAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "attachment")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid attachment ID")
		return
	}
	attachment, err := b.Database.GetAttachment(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That attachment doesn't exist anymore")
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to get attachment", err)
		return
	}

	file, err := b.OpenAttachment(attachment.ID)
	if err != nil {
		b.internalError(w, r, "failed to open attachment", err)
		return
	}
	defer func() {
		_ = file.Close()
	}()

	disposition := "attachment"
	for _, prefix := range inlineTypes {
		// SVGs are images that can carry scripts, so they are downloaded too.
		if strings.HasPrefix(attachment.ContentType, prefix) && !strings.Contains(attachment.ContentType, "svg") {
			disposition = "inline"
			break
		}
	}

	h := w.Header()
	h.Set("Content-Type", attachment.ContentType)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": attachment.Filename}))
	// The files are from Discord messages, so they never get to run anything on the website.
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	// An attachment never changes.
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", attachment.CreatedAt.Time, file)
}
