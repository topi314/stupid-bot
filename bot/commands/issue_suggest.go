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
	"github.com/topi314/stupid-bot/internal/issues"
)

// issueComponents are the AI's buttons under an issue, when it is set up: Suggest, Touch up when it has a description,
// and Restore when it was touched up.
func (c *commands) issueComponents(issue dbsqlc.Issue) []discord.LayoutComponent {
	if c.AI == nil {
		return []discord.LayoutComponent{}
	}
	buttons := []discord.ActionRowSubComponent{
		discord.NewSecondaryButton("✨ Suggest title & projects", fmt.Sprintf("/issue-suggestion/%d", issue.ID)),
	}
	if strings.TrimSpace(issue.Description) != "" {
		buttons = append(buttons, discord.NewSecondaryButton("✨ Touch up description", fmt.Sprintf("/issue-suggestion/%d/touch-up", issue.ID)))
	}
	if issue.OriginalDescription != nil {
		buttons = append(buttons, discord.NewSecondaryButton("Restore original text", fmt.Sprintf("/issue-suggestion/%d/restore", issue.ID)))
	}
	return []discord.LayoutComponent{discord.NewActionRow(buttons...)}
}

// issueTouchUpButton lets the AI touch up the issue's description, and updates the message the button is on.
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
	content := "✨ The AI touched up the description, **Restore original text** puts it back."
	if !changed {
		content = "✨ The AI found nothing to touch up."
	}
	_, err = e.UpdateInteractionResponse(c.issueMessageUpdate(issue, content))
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
	return e.UpdateMessage(c.issueMessageUpdate(issue, "The original text is back."))
}

// issueMessageUpdate shows an issue as it is now, with its buttons.
func (c *commands) issueMessageUpdate(issue dbsqlc.Issue, content string) discord.MessageUpdate {
	embeds := []discord.Embed{c.issueEmbed(issue)}
	components := c.issueComponents(issue)
	return discord.MessageUpdate{
		Content:    &content,
		Embeds:     &embeds,
		Components: &components,
	}
}

// issueSuggestButton asks the AI for the issue's title and projects, and shows them with buttons to apply or dismiss
// them. Nothing changes until they are applied.
func (c *commands) issueSuggestButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	issue, ok, err := c.issueFromVars(e)
	if !ok {
		return err
	}
	// The AI takes longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(true); err != nil {
		return err
	}

	suggestion, msg, err := c.SuggestIssue(e.Ctx, issue.Title, issue.Description)
	if msg != "" {
		_, err = e.UpdateInteractionResponse(updateMsg(msg))
		return err
	}
	if err != nil {
		slog.ErrorContext(e.Ctx, "failed to suggest issue", slog.Any("err", err))
		_, err = e.UpdateInteractionResponse(updateMsg("The AI couldn't suggest anything, please try again."))
		return err
	}

	projects := "*None*"
	if len(suggestion.Projects) > 0 {
		projects = projectList(suggestion.Projects)
	}
	content := fmt.Sprintf("✨ Suggestion for **#%d**:", issue.ID)
	// Apply reads the suggestion back from this embed, so it doesn't have to be kept anywhere else.
	var color int
	if len(suggestion.Projects) > 0 {
		color = issues.ProjectColor(suggestion.Projects[0])
	}
	embeds := []discord.Embed{{
		Color: color,
		Fields: []discord.EmbedField{
			{Name: "Title", Value: suggestion.Title},
			{Name: "Projects", Value: projects},
		},
	}}
	components := []discord.LayoutComponent{
		discord.NewActionRow(
			discord.NewSuccessButton("Apply", fmt.Sprintf("/issue-suggestion/%d/apply", issue.ID)),
			discord.NewSecondaryButton("Dismiss", fmt.Sprintf("/issue-suggestion/%d/dismiss", issue.ID)),
		),
	}
	_, err = e.UpdateInteractionResponse(discord.MessageUpdate{
		Content:    &content,
		Embeds:     &embeds,
		Components: &components,
	})
	return err
}

func (c *commands) issueSuggestApplyButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	issue, ok, err := c.issueFromVars(e)
	if !ok {
		return err
	}
	title, projects, ok := suggestionFromMessage(e.Message)
	if !ok {
		return e.CreateMessage(createMsg("That suggestion can't be read anymore, ask for a new one."))
	}
	title, description, msg := issues.Validate(title, issue.Description)
	if msg != "" {
		return e.CreateMessage(createMsg(msg))
	}

	issue, err = c.Database.UpdateIssue(e.Ctx, dbsqlc.UpdateIssueParams{
		ID:          issue.ID,
		Title:       title,
		Description: description,
		Status:      issue.Status,
		Projects:    projects,
	})
	if err != nil {
		return e.CreateMessage(createError("failed to update issue", err))
	}
	content := "Suggestion applied!"
	return e.UpdateMessage(discord.MessageUpdate{
		Content:    &content,
		Embeds:     &[]discord.Embed{c.issueEmbed(issue)},
		Components: &[]discord.LayoutComponent{},
	})
}

func (c *commands) issueSuggestDismissButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	content := "Suggestion dismissed."
	return e.UpdateMessage(discord.MessageUpdate{
		Content:    &content,
		Embeds:     &[]discord.Embed{},
		Components: &[]discord.LayoutComponent{},
	})
}

// suggestionFromMessage reads the title and projects back from a suggestion's embed.
func suggestionFromMessage(message discord.Message) (string, []string, bool) {
	if len(message.Embeds) == 0 {
		return "", nil, false
	}
	var title, projects string
	for _, field := range message.Embeds[0].Fields {
		switch field.Name {
		case "Title":
			title = field.Value
		case "Projects":
			projects = field.Value
		}
	}
	if title == "" {
		return "", nil, false
	}
	if projects == "*None*" {
		return title, []string{}, true
	}
	// projectList shows them like `bot` `website`.
	var list []string
	for _, project := range strings.Split(projects, "`") {
		if strings.TrimSpace(project) != "" {
			list = append(list, project)
		}
	}
	return title, issues.CleanProjects(list), true
}

// issueFromVars looks up the issue in the button's ID. When it returns false, it already answered the interaction.
func (c *commands) issueFromVars(e *handler.ComponentEvent) (dbsqlc.Issue, bool, error) {
	// Replies that aren't private show the buttons to everyone in the channel, but they are only for who made them.
	if metadata := e.Message.InteractionMetadata; metadata != nil && metadata.User.ID != e.User().ID {
		return dbsqlc.Issue{}, false, e.CreateMessage(createMsg("Only " + metadata.User.Mention() + " can use these buttons."))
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

// projectAutocomplete offers the projects issues have. For a list of them, like "bot, web", it completes the last one.
func (c *commands) projectAutocomplete(e *handler.AutocompleteEvent) error {
	focused := e.Data.Focused()
	value := e.Data.String(focused.Name)
	var before string
	current := value
	if focused.Name == "projects" {
		if i := strings.LastIndex(value, ","); i != -1 {
			before, current = value[:i+1]+" ", value[i+1:]
		}
	}
	current = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(current), "#"))

	projects, err := c.Database.ListProjects(e.Ctx)
	if err != nil {
		return err
	}
	choices := make([]discord.AutocompleteChoice, 0, 25)
	if current != "" && focused.Name == "projects" {
		// What was typed is a choice too, for new projects.
		choices = append(choices, discord.AutocompleteChoiceString{Name: truncate(value, 100), Value: truncate(value, 100)})
	}
	for _, project := range projects {
		if len(choices) == 25 {
			break
		}
		if !strings.Contains(strings.ToLower(project), current) || strings.EqualFold(project, current) && focused.Name == "projects" {
			continue
		}
		name := truncate(before+project, 100)
		choices = append(choices, discord.AutocompleteChoiceString{Name: name, Value: name})
	}
	return e.AutocompleteResult(choices)
}
