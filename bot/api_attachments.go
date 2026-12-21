package bot

import (
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

type attachmentResponse struct {
	// Key is the attachment's random ID, which its link uses so it can't be guessed.
	Key         string `json:"key"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	Width       *int32 `json:"width"`
	Height      *int32 `json:"height"`
}

func newAttachmentResponse(attachment dbsqlc.Attachment) attachmentResponse {
	return attachmentResponse{
		Key:         uuidString(attachment.Key),
		Filename:    attachment.Filename,
		ContentType: attachment.ContentType,
		Size:        attachment.Size,
		Width:       attachment.Width,
		Height:      attachment.Height,
	}
}

func uuidString(id pgtype.UUID) string {
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// attachmentsBy groups attachments by their note, issue or comment.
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
	var key pgtype.UUID
	if err := key.Scan(r.PathValue("attachment")); err != nil {
		writeError(w, http.StatusNotFound, "That attachment doesn't exist")
		return
	}
	attachment, err := b.Database.GetAttachmentByKey(r.Context(), key)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That attachment doesn't exist anymore")
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to get attachment", err)
		return
	}
	b.serveAttachment(w, r, attachment)
}

// serveAttachment sends the file of an attachment.
func (b *Bot) serveAttachment(w http.ResponseWriter, r *http.Request, attachment dbsqlc.Attachment) {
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

const (
	// maxUploadFiles is how many files can be uploaded at once.
	maxUploadFiles = 10
	// maxUploadBody caps an upload request, the files and the text sent along.
	maxUploadBody = maxUploadFiles*maxAttachmentSize + 1<<20
)

// readUpload reads a multipart upload from the website. The files are in "files", and the text fields stay readable
// with r.FormValue. It answers the request itself when it returns false.
func readUpload(w http.ResponseWriter, r *http.Request) ([]*multipart.FileHeader, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	// Up to 32 MB stay in memory, bigger files go to temporary files.
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Files can be at most %d MB each", maxAttachmentSize>>20))
			return nil, false
		}
		writeError(w, http.StatusBadRequest, "Invalid upload")
		return nil, false
	}
	files := r.MultipartForm.File["files"]
	if len(files) > maxUploadFiles {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("You can upload at most %d files at once", maxUploadFiles))
		return nil, false
	}
	for _, file := range files {
		if file.Size > maxAttachmentSize {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("%s is bigger than %d MB", file.Filename, maxAttachmentSize>>20))
			return nil, false
		}
	}
	return files, true
}

// storeUploads saves uploaded files for their owner.
func (b *Bot) storeUploads(r *http.Request, owner AttachmentOwner, files []*multipart.FileHeader) ([]attachmentResponse, error) {
	saved := make([]attachmentResponse, 0, len(files))
	for _, header := range files {
		file, err := header.Open()
		if err != nil {
			return saved, err
		}
		contentType := header.Header.Get("Content-Type")
		if contentType == "" {
			contentType = mime.TypeByExtension(filepath.Ext(header.Filename))
		}
		attachment, err := b.StoreFile(r.Context(), owner, filepath.Base(header.Filename), contentType, file, nil, nil)
		_ = file.Close()
		if err != nil {
			return saved, err
		}
		saved = append(saved, newAttachmentResponse(attachment))
	}
	return saved, nil
}

// handleIssueUpload adds files to an issue, like the ones picked when creating it on the website.
func (b *Bot) handleIssueUpload(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	if _, err := b.Database.GetIssue(r.Context(), id); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
		return
	} else if err != nil {
		b.internalError(w, r, "failed to get issue", err)
		return
	}

	files, ok := readUpload(w, r)
	if !ok {
		return
	}
	saved, err := b.storeUploads(r, IssueOwner(id), files)
	if err != nil {
		b.internalError(w, r, "failed to save upload", err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}
