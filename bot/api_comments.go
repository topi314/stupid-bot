package bot

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

type commentResponse struct {
	ID       int64     `json:"id"`
	Content  string    `json:"content"`
	AuthorID Snowflake `json:"author_id"`
	// AuthorName is the name someone gave when commenting through a share link, or the AI agent's that wrote it.
	AuthorName string `json:"author_name"`
	// ViaShare is whether the comment came through a share link, from someone without a login.
	ViaShare bool `json:"via_share"`
	// ViaBot is whether a bot, like an AI agent through the MCP server, wrote it.
	ViaBot bool `json:"via_bot"`
	// SourceURL links to the Discord message the comment was made from.
	SourceURL   *string              `json:"source_url"`
	CreatedAt   time.Time            `json:"created_at"`
	Attachments []attachmentResponse `json:"attachments"`
}

type commentsResponse struct {
	Comments []commentResponse `json:"comments"`
	Names    names             `json:"names"`
}

func newCommentResponse(comment dbsqlc.IssueComment) commentResponse {
	return commentResponse{
		ID:         comment.ID,
		Content:    comment.Content,
		AuthorID:   Snowflake(comment.AuthorID),
		AuthorName: comment.AuthorName,
		ViaShare:   comment.ViaShare,
		ViaBot:     comment.ViaBot,
		SourceURL:  comment.SourceURL,
		CreatedAt:  comment.CreatedAt.Time,
	}
}

// issueComments lists the comments of an issue with their attachments and the names they mention.
func (b *Bot) issueComments(r *http.Request, issueID int64) (commentsResponse, error) {
	comments, err := b.Database.ListComments(r.Context(), issueID)
	if err != nil {
		return commentsResponse{}, err
	}
	ids := make([]int64, len(comments))
	for i, comment := range comments {
		ids[i] = comment.ID
	}
	attachments, err := b.Database.ListCommentAttachments(r.Context(), ids)
	if err != nil {
		return commentsResponse{}, err
	}
	byComment := attachmentsBy(attachments, func(a dbsqlc.Attachment) *int64 { return a.CommentID })

	response := commentsResponse{Comments: make([]commentResponse, 0, len(comments))}
	var request nameRequest
	for _, comment := range comments {
		c := newCommentResponse(comment)
		c.Attachments = byComment[comment.ID]
		response.Comments = append(response.Comments, c)
		request.user(comment.AuthorID)
		request.mentions(comment.Content)
	}
	response.Names = b.resolveNames(r.Context(), request)
	return response, nil
}

func (b *Bot) handleComments(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	response, err := b.issueComments(r, id)
	if err != nil {
		b.internalError(w, r, "failed to list comments", err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// handleCreateComment adds a comment with files to an issue. It is a multipart form with "content" and "files".
func (b *Bot) handleCreateComment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	b.createComment(w, r, dbsqlc.CreateCommentParams{IssueID: id})
}

// maxAuthorName caps the name someone gives when commenting through a share link.
const maxAuthorName = 50

// handleCreateSharedComment adds a comment through a share link, from someone without a login. They can give a name.
func (b *Bot) handleCreateSharedComment(w http.ResponseWriter, r *http.Request) {
	issue, ok := b.sharedIssue(w, r)
	if !ok {
		return
	}
	b.createComment(w, r, dbsqlc.CreateCommentParams{IssueID: issue.ID, ViaShare: true})
}

// createComment reads a comment from a multipart form with "content", "name" (through share links) and "files", and
// adds it to the issue in params.
func (b *Bot) createComment(w http.ResponseWriter, r *http.Request, params dbsqlc.CreateCommentParams) {
	files, ok := readUpload(w, r)
	if !ok {
		return
	}
	params.Content = strings.TrimSpace(r.FormValue("content"))
	if params.Content == "" && len(files) == 0 {
		writeError(w, http.StatusBadRequest, "A comment needs some text or a file")
		return
	}
	if len(params.Content) > issues.MaxDescription {
		writeError(w, http.StatusBadRequest, "The comment is too long")
		return
	}
	if params.ViaShare {
		params.AuthorName = strings.TrimSpace(r.FormValue("name"))
		if len(params.AuthorName) > maxAuthorName {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("The name can be at most %d characters long", maxAuthorName))
			return
		}
	}
	id := params.IssueID

	comment, err := b.Database.CreateComment(r.Context(), params)
	if err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
			return
		}
		b.internalError(w, r, "failed to create comment", err)
		return
	}
	if err = b.Database.TouchIssue(r.Context(), id); err != nil {
		b.internalError(w, r, "failed to update issue", err)
		return
	}

	response := newCommentResponse(comment)
	response.Attachments, err = b.storeUploads(r, CommentOwner(comment.ID), files)
	if err != nil {
		b.internalError(w, r, "failed to save upload", err)
		return
	}
	actor := b.websiteActor(r)
	if params.ViaShare {
		actor = Actor{Share: true, ShareName: params.AuthorName}
	}
	if issue, err := b.Database.GetIssue(r.Context(), id); err == nil {
		b.NotifyComment(issue, comment, len(response.Attachments), actor)
	}
	writeJSON(w, http.StatusCreated, response)
}

func (b *Bot) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	issueID, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	commentID, ok := pathInt(r, "comment")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid comment ID")
		return
	}

	attachments, err := b.Database.ListCommentAttachments(r.Context(), []int64{commentID})
	if err != nil {
		b.internalError(w, r, "failed to list attachments", err)
		return
	}
	deleted, err := b.Database.DeleteComment(r.Context(), dbsqlc.DeleteCommentParams{ID: commentID, IssueID: issueID})
	if err != nil {
		b.internalError(w, r, "failed to delete comment", err)
		return
	}
	if deleted == 0 {
		writeError(w, http.StatusNotFound, "That comment doesn't exist anymore")
		return
	}
	b.DeleteAttachmentFiles(attachments)
	w.WriteHeader(http.StatusNoContent)
}

// getIssue answers the request itself when the issue can't be found.
func (b *Bot) getIssue(w http.ResponseWriter, r *http.Request, id int64) (dbsqlc.Issue, bool) {
	issue, err := b.Database.GetIssue(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
		return dbsqlc.Issue{}, false
	}
	if err != nil {
		b.internalError(w, r, "failed to get issue", err)
		return dbsqlc.Issue{}, false
	}
	return issue, true
}
