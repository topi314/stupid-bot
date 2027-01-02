package commands

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// issueTouchUpButton lets the AI touch up the issue's title, description and projects, and updates the message the button
// is on.
func (c *commands) issueTouchUpButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	issue, ok, err := c.issueFromVars(e)
	if !ok {
		return err
	}
	// The AI takes longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferUpdateMessage(); err != nil {
		return err
	}

	issue, changed, msg, err := c.TouchUpIssue(e.Ctx, issue)
	if err != nil {
		slog.ErrorContext(e.Ctx, "failed to touch up issue", slog.Any("err", err))
		msg = "The AI couldn't touch it up, please try again."
	}
	if msg != "" {
		_, err = e.CreateFollowupMessage(createMsg(msg))
		return err
	}
	content := "✨ The AI touched up the title, description, projects and labels. **Restore original text** puts the description back."
	if !changed {
		content = "✨ The AI found nothing to touch up."
	}
	_, err = e.UpdateInteractionResponse(v2Update(c.issueMessage(e.Ctx, issue, content)...))
	return err
}

// issueRestoreButton puts back the issue's description as it was written before the AI touched it up.
func (c *commands) issueRestoreButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	issue, ok, err := c.issueFromVars(e)
	if !ok {
		return err
	}
	issue, err = c.Database.RestoreIssueDescription(e.Ctx, issue.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return e.CreateMessage(createMsg("The issue has no original text to restore."))
	}
	if err != nil {
		return e.CreateMessage(createError("failed to restore the description", err))
	}
	return e.UpdateMessage(v2Update(c.issueMessage(e.Ctx, issue, "↩️ The original description is back.")...))
}

// issueFromVars looks up the issue in the button's ID. When it returns false, it already answered the interaction.
func (c *commands) issueFromVars(e *handler.ComponentEvent) (dbsqlc.Issue, bool, error) {
	if ok, err := c.ownMessage(e); !ok {
		return dbsqlc.Issue{}, false, err
	}
	id, err := strconv.ParseInt(e.Vars["issue_id"], 10, 64)
	if err != nil {
		return dbsqlc.Issue{}, false, e.CreateMessage(createError("invalid issue ID", err))
	}
	issue, err := c.Database.GetIssue(e.Ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbsqlc.Issue{}, false, e.CreateMessage(createMsg(fmt.Sprintf("Issue #%d doesn't exist anymore.", id)))
	}
	if err != nil {
		return dbsqlc.Issue{}, false, e.CreateMessage(createError("failed to get issue", err))
	}
	return issue, true, nil
}

// tagAutocomplete offers the projects or labels issues have, for the option being typed in. For a list of them, like
// "bot, web", it completes the last one.
func (c *commands) tagAutocomplete(e *handler.AutocompleteEvent) error {
	focused := e.Data.Focused()
	value := e.Data.String(focused.Name)
	// projects and labels take a list, project and label filter by one.
	list := focused.Name == "projects" || focused.Name == "labels"
	var before string
	current := value
	if list {
		if i := strings.LastIndex(value, ","); i != -1 {
			before, current = value[:i+1]+" ", value[i+1:]
		}
	}
	current = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(current), "#"))

	var tags []string
	var err error
	if focused.Name == "labels" || focused.Name == "label" {
		tags, err = c.Database.ListLabels(e.Ctx)
	} else {
		tags, err = c.Database.ListProjects(e.Ctx)
	}
	if err != nil {
		return err
	}
	choices := make([]discord.AutocompleteChoice, 0, 25)
	if current != "" && list {
		// What was typed is a choice too, for new ones.
		choices = append(choices, discord.AutocompleteChoiceString{Name: truncate(value, 100), Value: truncate(value, 100)})
	}
	if !list {
		// The filters can also list the issues without any.
		none := "No project"
		if focused.Name == "label" {
			none = "No labels"
		}
		if strings.Contains(strings.ToLower(none), current) || current == noTag {
			choices = append(choices, discord.AutocompleteChoiceString{Name: none, Value: noTag})
		}
	}
	for _, tag := range tags {
		if len(choices) == 25 {
			break
		}
		if !strings.Contains(strings.ToLower(tag), current) || strings.EqualFold(tag, current) && list {
			continue
		}
		name := truncate(before+tag, 100)
		choices = append(choices, discord.AutocompleteChoiceString{Name: name, Value: name})
	}
	return e.AutocompleteResult(choices)
}
