package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

const issuesPerPage = 10

// issueListState is what /issues list shows, kept in the listStore while its message can be paged through.
type issueListState struct {
	// Status is open, in_progress, closed, all, or active for everything not closed.
	Status string
	// Project and Label are empty for every issue and noTag for issues without any.
	Project string
	Label   string
}

// noTag is the project or label filter for issues without any, the website uses it too.
const noTag = "-"

// hasTag reports whether tags has tag, or for noTag, whether it's empty.
func hasTag(tags []string, tag string) bool {
	if tag == noTag {
		return len(tags) == 0
	}
	return slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, tag) })
}

var listStatuses = []struct{ value, label, emoji string }{
	{"active", "Active", "📌"},
	{issues.StatusOpen, "Open", issues.StatusEmoji(issues.StatusOpen)},
	{issues.StatusInProgress, "In progress", issues.StatusEmoji(issues.StatusInProgress)},
	{issues.StatusClosed, "Closed", issues.StatusEmoji(issues.StatusClosed)},
	{"all", "All", "🗂️"},
}

func (s issueListState) matches(issue dbsqlc.Issue) bool {
	switch s.Status {
	case "active":
		if issue.Status == issues.StatusClosed {
			return false
		}
	case "all":
	default:
		if issue.Status != s.Status {
			return false
		}
	}
	if s.Project != "" && !hasTag(issue.Projects, s.Project) {
		return false
	}
	if s.Label != "" && !hasTag(issue.Labels, s.Label) {
		return false
	}
	return true
}

func (c *commands) issueListCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	state := issueListState{
		Status:  "active",
		Project: strings.TrimPrefix(strings.TrimSpace(data.String("project")), "#"),
		Label:   strings.TrimPrefix(strings.TrimSpace(data.String("label")), "#"),
	}
	if status, ok := data.OptString("status"); ok && status != "" {
		state.Status = status
	}
	key := c.lists.put(&state)
	components, err := c.issueListPage(e.Ctx, key, &state, 0)
	if err != nil {
		return e.CreateMessage(createError("failed to list issues", err))
	}
	return e.CreateMessage(v2Message(issueFlags(data) == discord.MessageFlagEphemeral, components...))
}

// issueListPage shows a page of issues, with a dropdown to switch the status, one to show an issue, and ◀ ▶ to page.
func (c *commands) issueListPage(ctx context.Context, key string, state *issueListState, page int) ([]discord.LayoutComponent, error) {
	all, err := c.Database.ListIssues(ctx, nil)
	if err != nil {
		return nil, err
	}
	var list []dbsqlc.Issue
	for _, issue := range all {
		if state.matches(issue) {
			list = append(list, issue)
		}
	}
	page, pages, start, end := pageOf(page, len(list), issuesPerPage)

	filters := []string{}
	for _, s := range listStatuses {
		if s.value == state.Status {
			filters = append(filters, s.label)
		}
	}
	if state.Project == noTag {
		filters = append(filters, "No project")
	} else if state.Project != "" {
		filters = append(filters, projectList([]string{state.Project}))
	}
	if state.Label == noTag {
		filters = append(filters, "No labels")
	} else if state.Label != "" {
		filters = append(filters, "🔖 "+state.Label)
	}
	filters = append(filters, fmt.Sprintf("%d %s", len(list), plural(len(list), "issue", "issues")))

	var body strings.Builder
	for _, issue := range list[start:end] {
		fmt.Fprintf(&body, "%s **#%d** %s\n", issues.StatusEmoji(issue.Status), issue.ID, cut(issue.Title, 150))
		meta := []string{"updated " + timestamp(issue.UpdatedAt.Time)}
		if tags := tagLine(issue); tags != "" {
			meta = append([]string{tags}, meta...)
		}
		fmt.Fprintf(&body, "-# %s\n", strings.Join(meta, " · "))
	}
	if len(list) == 0 {
		body.WriteString("*No issues found.*")
	}

	statusOptions := make([]discord.StringSelectMenuOption, len(listStatuses))
	for i, s := range listStatuses {
		statusOptions[i] = discord.NewStringSelectMenuOption(s.label, s.value).
			WithEmoji(discord.ComponentEmoji{Name: s.emoji}).
			WithDefault(s.value == state.Status)
	}

	container := []discord.ContainerSubComponent{
		discord.NewTextDisplay("## Issues\n-# " + strings.Join(filters, " · ")),
		discord.NewActionRow(discord.NewStringSelectMenu(fmt.Sprintf("/issue-list/%s/status", key), "Status", statusOptions...)),
		discord.NewSmallSeparator(),
		discord.NewTextDisplay(strings.TrimSpace(body.String())),
	}
	if len(list) > 0 {
		options := make([]discord.StringSelectMenuOption, 0, end-start)
		for _, issue := range list[start:end] {
			option := discord.NewStringSelectMenuOption(cut(fmt.Sprintf("#%d %s", issue.ID, issue.Title), 100), strconv.FormatInt(issue.ID, 10)).
				WithEmoji(discord.ComponentEmoji{Name: issues.StatusEmoji(issue.Status)})
			if tags := strings.Join(append(slices.Clone(issue.Projects), issue.Labels...), ", "); tags != "" {
				option = option.WithDescription(cut(tags, 100))
			}
			options = append(options, option)
		}
		container = append(container,
			discord.NewSmallSeparator(),
			discord.NewActionRow(discord.NewStringSelectMenu("/issue-show", "Show an issue…", options...)),
		)
	}
	if pages > 1 {
		container = append(container, pageButtons(fmt.Sprintf("/issue-list/%s/page", key), page, pages))
	}
	return []discord.LayoutComponent{discord.NewContainer(container...)}, nil
}

func (c *commands) issueListPageButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	if ok, err := c.ownMessage(e); !ok {
		return err
	}
	state, ok := c.lists.get(e.Vars["list"])
	if !ok {
		return e.CreateMessage(createMsg(listTooOld))
	}
	page, _ := strconv.Atoi(e.Vars["page"])
	components, err := c.issueListPage(e.Ctx, e.Vars["list"], state.(*issueListState), page)
	if err != nil {
		return e.CreateMessage(createError("failed to list issues", err))
	}
	return e.UpdateMessage(v2Update(components...))
}

func (c *commands) issueListStatusSelect(data discord.SelectMenuInteractionData, e *handler.ComponentEvent) error {
	if ok, err := c.ownMessage(e); !ok {
		return err
	}
	state, ok := c.lists.get(e.Vars["list"])
	if !ok {
		return e.CreateMessage(createMsg(listTooOld))
	}
	values := data.(discord.StringSelectMenuInteractionData).Values
	if len(values) > 0 {
		state.(*issueListState).Status = values[0]
	}
	components, err := c.issueListPage(e.Ctx, e.Vars["list"], state.(*issueListState), 0)
	if err != nil {
		return e.CreateMessage(createError("failed to list issues", err))
	}
	return e.UpdateMessage(v2Update(components...))
}

// issueShowSelect shows the picked issue's card, only to whoever picked it.
func (c *commands) issueShowSelect(data discord.SelectMenuInteractionData, e *handler.ComponentEvent) error {
	values := data.(discord.StringSelectMenuInteractionData).Values
	if len(values) == 0 {
		return e.DeferUpdateMessage()
	}
	id, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil {
		return e.CreateMessage(createError("invalid issue ID", err))
	}
	issue, err := c.Database.GetIssue(e.Ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return e.CreateMessage(createMsg(fmt.Sprintf("Issue #%d doesn't exist anymore.", id)))
	}
	if err != nil {
		return e.CreateMessage(createError("failed to get issue", err))
	}
	return e.CreateMessage(v2Message(true, c.issueMessage(e.Ctx, issue, "")...))
}

// issueStatusButton moves an issue on from its card, like Start or Close, and updates the card.
func (c *commands) issueStatusButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	issue, ok, err := c.issueFromVars(e)
	if !ok {
		return err
	}
	status := e.Vars["status"]
	if !issues.ValidStatus(status) {
		return e.CreateMessage(createMsg("That isn't a status."))
	}
	from := issue.Status
	if from != status {
		if issue, err = c.Database.SetIssueStatus(e.Ctx, dbsqlc.SetIssueStatusParams{ID: issue.ID, Status: status}); err != nil {
			return e.CreateMessage(createError("failed to update issue", err))
		}
		c.NotifyStatus(issue, from, bot.UserActor(e.User().ID))
	}
	return e.UpdateMessage(v2Update(c.issueMessage(e.Ctx, issue, fmt.Sprintf("%s %s.", issues.StatusEmoji(issue.Status), statusDone(issue.Status, from)))...))
}

// statusDone says what happened to an issue's status, like "Closed".
func statusDone(status string, from string) string {
	switch {
	case status == issues.StatusClosed:
		return "Closed"
	case status == issues.StatusInProgress:
		return "Started"
	case from == issues.StatusClosed:
		return "Reopened"
	}
	return "Marked " + strings.ToLower(issues.StatusLabel(status))
}

// ownMessage reports whether whoever clicked made the message the component is on. Replies that aren't private show
// their components to everyone in the channel, but they are only for who made them. When it returns false, it already
// answered the interaction.
func (c *commands) ownMessage(e *handler.ComponentEvent) (bool, error) {
	if metadata := e.Message.InteractionMetadata; metadata != nil && metadata.User.ID != e.User().ID {
		return false, e.CreateMessage(createMsg("Only " + metadata.User.Mention() + " can use these."))
	}
	return true, nil
}

func plural(n int, one string, many string) string {
	if n == 1 {
		return one
	}
	return many
}
