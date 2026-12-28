package bot

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

// IssueDraft is an issue as someone wrote it, before the AI looked at it. Only the title or the description are needed.
type IssueDraft struct {
	Title       string
	Description string
	Projects    []string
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
	if a.Tagged {
		did = append(did, "picked its projects")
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

// CreateIssue creates an issue. When the AI is set up, it names the issue when it has no title, picks its projects when
// it has none, and touches up its description, keeping the original. This takes a few seconds. msg is for the user when
// something is wrong with the issue.
func (b *Bot) CreateIssue(ctx context.Context, draft IssueDraft) (dbsqlc.Issue, IssueAI, string, error) {
	title := strings.TrimSpace(draft.Title)
	description := strings.TrimSpace(draft.Description)
	projects := issues.CleanProjects(draft.Projects)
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
		existing, err := b.Database.ListProjects(ctx)
		if err != nil {
			return dbsqlc.Issue{}, IssueAI{}, "", err
		}
		suggestion, err := b.AI.Suggest(ctx, title, description, existing, true)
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
		OriginalDescription: original,
		SourceURL:           draft.SourceURL,
	})
	if err != nil {
		return dbsqlc.Issue{}, IssueAI{}, "", err
	}
	b.NotifyNewIssue(issue, draft.Actor)
	return issue, result, "", nil
}

// TouchUpIssue lets the AI touch up an existing issue's description, keeping the original. changed is false when the AI
// found nothing to change. msg is for the user when it can't be done.
func (b *Bot) TouchUpIssue(ctx context.Context, issue dbsqlc.Issue) (dbsqlc.Issue, bool, string, error) {
	if b.AI == nil {
		return issue, false, "The AI isn't set up, see ai in the config", nil
	}
	if strings.TrimSpace(issue.Description) == "" {
		return issue, false, "The issue has no description to touch up", nil
	}
	existing, err := b.Database.ListProjects(ctx)
	if err != nil {
		return issue, false, "", err
	}
	suggestion, err := b.AI.Suggest(ctx, issue.Title, issue.Description, existing, true)
	if err != nil {
		return issue, false, "", err
	}
	if suggestion.Description == "" || suggestion.Description == strings.TrimSpace(issue.Description) {
		return issue, false, "", nil
	}
	issue, err = b.Database.TouchUpIssue(ctx, dbsqlc.TouchUpIssueParams{
		ID:          issue.ID,
		Description: suggestion.Description,
		Original:    issue.Description,
	})
	return issue, err == nil, "", err
}
