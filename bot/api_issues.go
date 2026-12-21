package bot

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

type issuesResponse struct {
	Issues []issueResponse `json:"issues"`
	Names  names           `json:"names"`
}

type issueResponse struct {
	ID          int64                `json:"id"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Status      string               `json:"status"`
	CreatedBy   Snowflake            `json:"created_by"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
	ClosedAt    *time.Time           `json:"closed_at"`
	Attachments []attachmentResponse `json:"attachments"`
	Comments    int64                `json:"comments"`
	// ShareCode is in the issue's share link, nil while it isn't shared.
	ShareCode *string `json:"share_code"`
}

func newIssueResponse(issue dbsqlc.Issue) issueResponse {
	response := issueResponse{
		ID:          issue.ID,
		Title:       issue.Title,
		Description: issue.Description,
		Status:      issue.Status,
		CreatedBy:   Snowflake(issue.CreatedBy),
		CreatedAt:   issue.CreatedAt.Time,
		UpdatedAt:   issue.UpdatedAt.Time,
		ShareCode:   issue.ShareCode,
	}
	if issue.ClosedAt.Valid {
		response.ClosedAt = &issue.ClosedAt.Time
	}
	return response
}

func (b *Bot) handleIssues(w http.ResponseWriter, r *http.Request) {
	var status *string
	if s := r.URL.Query().Get("status"); s != "" {
		if !issues.ValidStatus(s) {
			writeError(w, http.StatusBadRequest, "Unknown status")
			return
		}
		status = &s
	}

	list, err := b.Database.ListIssues(r.Context(), status)
	if err != nil {
		b.internalError(w, r, "failed to list issues", err)
		return
	}

	response, names, err := b.issueResponses(r.Context(), list)
	if err != nil {
		b.internalError(w, r, "failed to list issues", err)
		return
	}
	writeJSON(w, http.StatusOK, issuesResponse{Issues: response, Names: names})
}

type issueDetailResponse struct {
	Issue issueResponse `json:"issue"`
	Names names         `json:"names"`
}

// handleIssue is one issue, for its own page.
func (b *Bot) handleIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	issue, ok := b.getIssue(w, r, id)
	if !ok {
		return
	}
	response, names, err := b.issueResponses(r.Context(), []dbsqlc.Issue{issue})
	if err != nil {
		b.internalError(w, r, "failed to get issue", err)
		return
	}
	writeJSON(w, http.StatusOK, issueDetailResponse{Issue: response[0], Names: names})
}

// issueResponses adds the attachments and comment counts to issues, and looks up the names they mention.
func (b *Bot) issueResponses(ctx context.Context, list []dbsqlc.Issue) ([]issueResponse, names, error) {
	ids := make([]int64, len(list))
	for i, issue := range list {
		ids[i] = issue.ID
	}
	attachments, err := b.Database.ListIssueAttachments(ctx, ids)
	if err != nil {
		return nil, names{}, err
	}
	byIssue := attachmentsBy(attachments, func(a dbsqlc.Attachment) *int64 { return a.IssueID })
	commentCounts, err := b.Database.CountComments(ctx, ids)
	if err != nil {
		return nil, names{}, err
	}
	comments := map[int64]int64{}
	for _, count := range commentCounts {
		comments[count.IssueID] = count.Count
	}

	response := make([]issueResponse, 0, len(list))
	var request nameRequest
	for _, issue := range list {
		issueResponse := newIssueResponse(issue)
		issueResponse.Attachments = byIssue[issue.ID]
		issueResponse.Comments = comments[issue.ID]
		response = append(response, issueResponse)
		request.user(issue.CreatedBy)
		request.mentions(issue.Title)
		request.mentions(issue.Description)
	}
	return response, b.resolveNames(ctx, request), nil
}

type issueRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

func (b *Bot) handleCreateIssue(w http.ResponseWriter, r *http.Request) {
	var request issueRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	title, description, msg := issues.Validate(request.Title, request.Description)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	issue, err := b.Database.CreateIssue(r.Context(), dbsqlc.CreateIssueParams{
		Title:       title,
		Description: description,
	})
	if err != nil {
		b.internalError(w, r, "failed to create issue", err)
		return
	}
	writeJSON(w, http.StatusCreated, newIssueResponse(issue))
}

func (b *Bot) handleUpdateIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	var request issueRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	title, description, msg := issues.Validate(request.Title, request.Description)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !issues.ValidStatus(request.Status) {
		writeError(w, http.StatusBadRequest, "Unknown status")
		return
	}

	issue, err := b.Database.UpdateIssue(r.Context(), dbsqlc.UpdateIssueParams{
		ID:          id,
		Title:       title,
		Description: description,
		Status:      request.Status,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to update issue", err)
		return
	}
	writeJSON(w, http.StatusOK, newIssueResponse(issue))
}

func (b *Bot) handleDeleteIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}

	// The issue's comments and their files go with it.
	attachments, err := b.Database.ListAllIssueAttachments(r.Context(), id)
	if err != nil {
		b.internalError(w, r, "failed to list attachments", err)
		return
	}
	deleted, err := b.Database.DeleteIssue(r.Context(), id)
	if err != nil {
		b.internalError(w, r, "failed to delete issue", err)
		return
	}
	if deleted == 0 {
		writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
		return
	}
	b.DeleteAttachmentFiles(attachments)
	w.WriteHeader(http.StatusNoContent)
}
