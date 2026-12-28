package bot

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/topi314/stupid-bot/internal/ai"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

// IssueDraft is an issue as someone wrote it, before the AI looked at it. Only the title or the description are needed.
type IssueDraft struct {
	Title       string
	Description string
	Projects    []string
	Labels      []string
	CreatedBy   int64
	// SourceURL links to the Discord message the issue was made from.
	SourceURL *string
	// Actor is who creates it, for the notifications.
	Actor Actor
}

// IssueAI is what the AI did to a new issue.
type IssueAI struct {
	// Named is whether it wrote the title, since there was none.
	Named bool `json:"named"`
	// Tagged is whether it picked the projects, since there were none.
	Tagged bool `json:"tagged"`
	// Labeled is whether it picked the labels, since there were none.
	Labeled bool `json:"labeled"`
	// TouchedUp is whether it changed the description. The original is kept with the issue.
	TouchedUp bool `json:"touched_up"`
	// Failed is whether it was asked but couldn't help.
	Failed bool `json:"failed"`
}

// Summary says what the AI did, for the reply in Discord.
func (a IssueAI) Summary() string {
	if a.Failed {
		return "⚠️ The AI couldn't look at it this time."
	}
	var did []string
	if a.Named {
		did = append(did, "named it")
	}
	switch {
	case a.Tagged && a.Labeled:
		did = append(did, "picked its projects and labels")
	case a.Tagged:
		did = append(did, "picked its projects")
	case a.Labeled:
		did = append(did, "picked its labels")
	}
	if a.TouchedUp {
		did = append(did, "touched up the description (the original is kept on the website)")
	}
	switch len(did) {
	case 0:
		return ""
	case 1:
		return "✨ The AI " + did[0] + "."
	default:
		return "✨ The AI " + strings.Join(did[:len(did)-1], ", ") + " and " + did[len(did)-1] + "."
	}
}

// CreateIssue creates an issue. When the AI is set up, it names the issue when it has no title, picks its projects and
// labels when it has none, and touches up its description, keeping the original. This takes a few seconds. msg is for the user when
// something is wrong with the issue.
func (b *Bot) CreateIssue(ctx context.Context, draft IssueDraft) (dbsqlc.Issue, IssueAI, string, error) {
	title := strings.TrimSpace(draft.Title)
	description := strings.TrimSpace(draft.Description)
	projects := issues.CleanTags(draft.Projects)
	labels := issues.CleanTags(draft.Labels)
	switch {
	case title == "" && description == "":
		return dbsqlc.Issue{}, IssueAI{}, "An issue needs a title or a description", nil
	case len(title) > issues.MaxTitle:
		return dbsqlc.Issue{}, IssueAI{}, fmt.Sprintf("The title can be at most %d characters long", issues.MaxTitle), nil
	case len(description) > issues.MaxDescription:
		return dbsqlc.Issue{}, IssueAI{}, fmt.Sprintf("The description can be at most %d characters long", issues.MaxDescription), nil
	}

	var result IssueAI
	var original *string
	if b.AI != nil {
		request, err := b.aiRequest(ctx, title, description, projects, labels)
		if err != nil {
			return dbsqlc.Issue{}, IssueAI{}, "", err
		}
		suggestion, err := b.AI.Suggest(ctx, request)
		if err != nil {
			// The issue matters more than its looks, so it is created anyway.
			slog.WarnContext(ctx, "failed to ask the AI about a new issue", slog.Any("err", err))
			result.Failed = true
		} else {
			if title == "" {
				title = suggestion.Title
				result.Named = true
			}
			if len(projects) == 0 && len(suggestion.Projects) > 0 {
				projects = suggestion.Projects
				result.Tagged = true
			}
			if len(labels) == 0 && len(suggestion.Labels) > 0 {
				labels = suggestion.Labels
				result.Labeled = true
			}
			if suggestion.Description != "" && suggestion.Description != description {
				written := description
				original = &written
				description = suggestion.Description
				result.TouchedUp = true
			}
		}
	}
	if title == "" {
		title = issues.TitleFrom(description)
	}
	issue, err := b.Database.CreateIssue(ctx, dbsqlc.CreateIssueParams{
		Title:               title,
		Description:         description,
		CreatedBy:           draft.CreatedBy,
		Projects:            projects,
		Labels:              labels,
		OriginalDescription: original,
		SourceURL:           draft.SourceURL,
	})
	if err != nil {
		return dbsqlc.Issue{}, IssueAI{}, "", err
	}
	b.NotifyNewIssue(issue, draft.Actor)
	return issue, result, "", nil
}

// aiRequest asks the AI to touch up an issue, with the projects and labels other issues have to pick from.
func (b *Bot) aiRequest(ctx context.Context, title string, description string, projects []string, labels []string) (ai.Request, error) {
	existing, err := b.Database.ListProjects(ctx)
	if err != nil {
		return ai.Request{}, err
	}
	existingLabels, err := b.Database.ListLabels(ctx)
	if err != nil {
		return ai.Request{}, err
	}
	return ai.Request{
		Title:          title,
		Description:    description,
		Projects:       projects,
		Labels:         labels,
		Existing:       existing,
		ExistingLabels: existingLabels,
		TouchUp:        true,
	}, nil
}

// TouchUpIssue lets the AI touch up an existing issue: its title, description, projects and labels. The description as
// it was written is kept, so it can be restored. changed is false when the AI found nothing to change. msg is for the
// user when it can't be done.
func (b *Bot) TouchUpIssue(ctx context.Context, issue dbsqlc.Issue) (dbsqlc.Issue, bool, string, error) {
	if b.AI == nil {
		return issue, false, "The AI isn't set up, see ai in the config", nil
	}
	request, err := b.aiRequest(ctx, issue.Title, issue.Description, issue.Projects, issue.Labels)
	if err != nil {
		return issue, false, "", err
	}
	suggestion, err := b.AI.Suggest(ctx, request)
	if err != nil {
		return issue, false, "", err
	}

	title, description, projects, labels := issue.Title, issue.Description, issue.Projects, issue.Labels
	if suggestion.Title != "" {
		title = suggestion.Title
	}
	if suggestion.Description != "" {
		description = suggestion.Description
	}
	if len(suggestion.Projects) > 0 {
		projects = suggestion.Projects
	}
	if len(suggestion.Labels) > 0 {
		labels = suggestion.Labels
	}
	if title == issue.Title && strings.TrimSpace(description) == strings.TrimSpace(issue.Description) &&
		slices.Equal(projects, issue.Projects) && slices.Equal(labels, issue.Labels) {
		return issue, false, "", nil
	}
	issue, err = b.Database.TouchUpIssue(ctx, dbsqlc.TouchUpIssueParams{
		ID:          issue.ID,
		Title:       title,
		Description: description,
		Projects:    projects,
		Labels:      labels,
	})
	return issue, err == nil, "", err
}
