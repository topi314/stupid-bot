package bot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/ai"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

type issuesResponse struct {
	Issues []issueResponse `json:"issues"`
	Names  names           `json:"names"`
}

type issueResponse struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// OriginalDescription is the description as it was written, when the AI touched it up.
	OriginalDescription *string  `json:"original_description"`
	Status              string   `json:"status"`
	Projects            []string `json:"projects"`
	// SourceURL links to the Discord message the issue was made from.
	SourceURL   *string              `json:"source_url"`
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
		ID:                  issue.ID,
		Title:               issue.Title,
		Description:         issue.Description,
		OriginalDescription: issue.OriginalDescription,
		Status:              issue.Status,
		Projects:            issue.Projects,
		SourceURL:           issue.SourceURL,
		CreatedBy:           Snowflake(issue.CreatedBy),
		CreatedAt:           issue.CreatedAt.Time,
		UpdatedAt:           issue.UpdatedAt.Time,
		ShareCode:           issue.ShareCode,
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
	// Projects stay as they are when they aren't sent.
	Projects *[]string `json:"projects"`
}

// projects cleans the request's projects, nil when it has none.
func (r issueRequest) projects() []string {
	if r.Projects == nil {
		return nil
	}
	return issues.CleanProjects(*r.Projects)
}

// handleCreateIssue creates an issue. The title may be left empty for the AI to name it, see CreateIssue.
func (b *Bot) handleCreateIssue(w http.ResponseWriter, r *http.Request) {
	var request issueRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	issue, result, msg, err := b.CreateIssue(r.Context(), IssueDraft{
		Title:       request.Title,
		Description: request.Description,
		Projects:    request.projects(),
		Actor:       b.websiteActor(r),
	})
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to create issue", err)
		return
	}
	writeJSON(w, http.StatusCreated, createdIssueResponse{issueResponse: newIssueResponse(issue), AI: result})
}

type createdIssueResponse struct {
	issueResponse
	// AI is what the AI did to the issue.
	AI IssueAI `json:"ai"`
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

	old, ok := b.getIssue(w, r, id)
	if !ok {
		return
	}
	issue, err := b.Database.UpdateIssue(r.Context(), dbsqlc.UpdateIssueParams{
		ID:          id,
		Title:       title,
		Description: description,
		Status:      request.Status,
		Projects:    request.projects(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That issue doesn't exist anymore")
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to update issue", err)
		return
	}
	b.NotifyStatus(issue, old.Status, b.websiteActor(r))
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

type projectsResponse struct {
	// Projects are the projects issues have, the most used first.
	Projects []string `json:"projects"`
	// Suggestions is whether the AI can suggest titles and projects, see ai in the config.
	Suggestions bool `json:"suggestions"`
}

func (b *Bot) handleProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := b.Database.ListProjects(r.Context())
	if err != nil {
		b.internalError(w, r, "failed to list projects", err)
		return
	}
	writeJSON(w, http.StatusOK, projectsResponse{Projects: projects, Suggestions: b.AI != nil})
}

type suggestRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// handleSuggestIssue asks the AI for an issue's title and projects. Nothing is saved, the editor fills them in.
func (b *Bot) handleSuggestIssue(w http.ResponseWriter, r *http.Request) {
	var request suggestRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	suggestion, msg, err := b.SuggestIssue(r.Context(), request.Title, request.Description)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to suggest issue", slog.Any("err", err))
		writeError(w, http.StatusBadGateway, "The AI couldn't suggest anything, please try again")
		return
	}
	writeJSON(w, http.StatusOK, suggestion)
}

// SuggestIssue asks the AI for an issue's title and projects, reusing the projects other issues have. msg is for the
// user when there is nothing to suggest from, or no AI.
func (b *Bot) SuggestIssue(ctx context.Context, title string, description string) (ai.Suggestion, string, error) {
	if b.AI == nil {
		return ai.Suggestion{}, "Suggestions aren't set up, see ai in the config", nil
	}
	title, description = strings.TrimSpace(title), strings.TrimSpace(description)
	if title == "" && description == "" {
		return ai.Suggestion{}, "Write something about the issue first", nil
	}
	if len(title) > issues.MaxTitle || len(description) > issues.MaxDescription {
		return ai.Suggestion{}, "The issue is too long", nil
	}
	existing, err := b.Database.ListProjects(ctx)
	if err != nil {
		return ai.Suggestion{}, "", err
	}
	suggestion, err := b.AI.Suggest(ctx, title, description, existing, false)
	return suggestion, "", err
}

// handleTouchUpIssue lets the AI touch up an issue's description, keeping the original.
func (b *Bot) handleTouchUpIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	issue, ok := b.getIssue(w, r, id)
	if !ok {
		return
	}
	issue, changed, msg, err := b.TouchUpIssue(r.Context(), issue)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to touch up issue", slog.Any("err", err))
		writeError(w, http.StatusBadGateway, "The AI couldn't touch it up, please try again")
		return
	}
	writeJSON(w, http.StatusOK, touchedUpResponse{issueResponse: newIssueResponse(issue), Changed: changed})
}

type touchedUpResponse struct {
	issueResponse
	// Changed is false when the AI found nothing to change.
	Changed bool `json:"changed"`
}

// handleRestoreIssueDescription puts back the description as it was written before the AI touched it up.
func (b *Bot) handleRestoreIssueDescription(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "issue")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid issue ID")
		return
	}
	issue, err := b.Database.RestoreIssueDescription(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That issue has no original text to restore")
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to restore issue description", err)
		return
	}
	writeJSON(w, http.StatusOK, newIssueResponse(issue))
}

// websiteActor is who is logged in on the website, for the notifications.
func (b *Bot) websiteActor(r *http.Request) Actor {
	id, _ := b.sessionUser(r)
	return UserActor(id)
}
