package bot

import (
	"crypto/rand"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// An issue can be shared with a link anyone can open without logging in. It shows just that issue, its comments and
// their files, read-only. Sharing it again keeps the link, unsharing it turns the link off.

func (b *Bot) handleShareIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	issue, ok := b.getIssue(w, r, id)
	if !ok {
		return
	}
	if issue.ShareCode == nil {
		code := rand.Text()
		var err error
		if issue, err = b.Database.SetIssueShareCode(r.Context(), dbsqlc.SetIssueShareCodeParams{ID: id, ShareCode: &code}); err != nil {
			b.internalError(w, r, "failed to share issue", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, b.newIssueResponse(issue))
}

func (b *Bot) handleUnshareIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	issue, err := b.Database.SetIssueShareCode(r.Context(), dbsqlc.SetIssueShareCodeParams{ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to unshare issue", err)
		return
	}
	writeJSON(w, http.StatusOK, b.newIssueResponse(issue))
}

type sharedIssueResponse struct {
	Issue    issueResponse     `json:"issue"`
	Comments []commentResponse `json:"comments"`
	Names    names             `json:"names"`
}

// sharedIssue answers the request itself when the share link doesn't work (anymore).
func (b *Bot) sharedIssue(w http.ResponseWriter, r *http.Request) (dbsqlc.Issue, bool) {
	code := r.PathValue("code")
	issue, err := b.Database.GetIssueByShareCode(r.Context(), &code)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "This link doesn't work anymore")
		return dbsqlc.Issue{}, false
	}
	if err != nil {
		b.internalError(w, r, "failed to get shared issue", err)
		return dbsqlc.Issue{}, false
	}
	return issue, true
}

func (b *Bot) handleSharedIssue(w http.ResponseWriter, r *http.Request) {
	issue, ok := b.sharedIssue(w, r)
	if !ok {
		return
	}
	attachments, err := b.Database.ListIssueAttachments(r.Context(), []int64{issue.ID})
	if err != nil {
		b.internalError(w, r, "failed to list attachments", err)
		return
	}
	comments, err := b.issueComments(r, issue.ID)
	if err != nil {
		b.internalError(w, r, "failed to list comments", err)
		return
	}

	response := b.newIssueResponse(issue)
	// The preview is behind a login. The people the issue is shared with only get to it when it has a preview share,
	// whose link lets them in.
	response.PreviewURL = nil
	previewShares, err := b.issuePreviewShares(r.Context(), []int64{issue.ID})
	if err != nil {
		b.internalError(w, r, "failed to list preview shares", err)
		return
	}
	if share, ok := previewShares[issue.ID]; ok {
		link := previewShareLink(share)
		response.PreviewURL = &link
	}
	response.Attachments = attachmentsBy(attachments, func(a dbsqlc.Attachment) *int64 { return a.IssueID })[issue.ID]
	response.Comments = int64(len(comments.Comments))

	var request nameRequest
	request.user(issue.CreatedBy)
	request.mentions(issue.Title)
	request.mentions(issue.Description)
	names := b.resolveNames(r.Context(), request)
	for id, user := range comments.Names.Users {
		names.Users[id] = user
	}
	for id, channel := range comments.Names.Channels {
		names.Channels[id] = channel
	}
	for id, guild := range comments.Names.Guilds {
		names.Guilds[id] = guild
	}

	writeJSON(w, http.StatusOK, sharedIssueResponse{
		Issue:    response,
		Comments: comments.Comments,
		Names:    names,
	})
}

// handleSharedAttachment sends a file of a shared issue or of its comments, and nothing else.
func (b *Bot) handleSharedAttachment(w http.ResponseWriter, r *http.Request) {
	issue, ok := b.sharedIssue(w, r)
	if !ok {
		return
	}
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

	belongs := attachment.IssueID != nil && *attachment.IssueID == issue.ID
	if !belongs && attachment.CommentID != nil {
		comment, err := b.Database.GetComment(r.Context(), *attachment.CommentID)
		belongs = err == nil && comment.IssueID == issue.ID
	}
	if !belongs {
		writeError(w, http.StatusNotFound, "That attachment doesn't exist")
		return
	}
	b.serveAttachment(w, r, attachment)
}
