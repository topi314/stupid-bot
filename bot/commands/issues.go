package commands

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

var issueOption = discord.ApplicationCommandOptionString{
	Name:         "issue",
	Description:  "The issue",
	Required:     true,
	Autocomplete: true,
}

var privateOption = discord.ApplicationCommandOptionBool{
	Name:        "private",
	Description: "Whether only you can see the reply (default: true)",
}

var issuesCommand = discord.SlashCommandCreate{
	Name:        "issues",
	Description: "Manages issues",
	Options: []discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionSubCommand{
			Name:        "create",
			Description: "Creates an issue",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionString{
					Name:        "title",
					Description: "What the issue is about, the AI names it when you leave this out",
					MaxLength:   intPtr(issues.MaxTitle),
				},
				discord.ApplicationCommandOptionString{
					Name:        "description",
					Description: "More details",
					MaxLength:   intPtr(issues.MaxDescription),
				},
				discord.ApplicationCommandOptionString{
					Name:         "projects",
					Description:  "Projects it belongs to, separated by commas",
					MaxLength:    intPtr(500),
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionString{
					Name:         "labels",
					Description:  "What kind of issue it is, like bug or feature, separated by commas",
					MaxLength:    intPtr(500),
					Autocomplete: true,
				},
				privateOption,
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "list",
			Description: "Lists issues",
			Options: []discord.ApplicationCommandOption{
				discord.ApplicationCommandOptionString{
					Name:        "status",
					Description: "Which issues to list (default: everything not closed)",
					Choices: []discord.ApplicationCommandOptionChoiceString{
						{Name: "Open", Value: issues.StatusOpen},
						{Name: "In progress", Value: issues.StatusInProgress},
						{Name: "Closed", Value: issues.StatusClosed},
						{Name: "All", Value: "all"},
					},
				},
				discord.ApplicationCommandOptionString{
					Name:         "project",
					Description:  "Only issues in this project",
					Autocomplete: true,
				},
				discord.ApplicationCommandOptionString{
					Name:         "label",
					Description:  "Only issues with this label",
					Autocomplete: true,
				},
				privateOption,
			},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "show",
			Description: "Shows an issue",
			Options:     []discord.ApplicationCommandOption{issueOption, privateOption},
		},
		discord.ApplicationCommandOptionSubCommand{
			Name:        "close",
			Description: "Closes an issue",
			Options:     []discord.ApplicationCommandOption{issueOption, privateOption},
		},
		issueCommentSubCommand,
		discord.ApplicationCommandOptionSubCommand{
			Name:        "reopen",
			Description: "Reopens a closed issue",
			Options:     []discord.ApplicationCommandOption{issueOption, privateOption},
		},
	},
	IntegrationTypes: []discord.ApplicationIntegrationType{
		discord.ApplicationIntegrationTypeUserInstall,
	},
	Contexts: []discord.InteractionContextType{
		discord.InteractionContextTypeGuild,
		discord.InteractionContextTypeBotDM,
		discord.InteractionContextTypePrivateChannel,
	},
}

func intPtr(i int) *int {
	return &i
}

// issueFlags makes issue replies ephemeral unless private is set to false.
func issueFlags(data discord.SlashCommandInteractionData) discord.MessageFlags {
	if private, ok := data.OptBool("private"); ok && !private {
		return 0
	}
	return discord.MessageFlagEphemeral
}

func issueReply(data discord.SlashCommandInteractionData, content string) discord.MessageCreate {
	return discord.MessageCreate{
		Content: content,
		Flags:   issueFlags(data),
	}
}

// issueEmbed shows an issue, its title linking to its page on the website when that is set up.
func (c *commands) issueEmbed(issue dbsqlc.Issue) discord.Embed {
	description := issue.Description
	if description == "" {
		description = "*No description*"
	}

	fields := []discord.EmbedField{
		{Name: "Status", Value: fmt.Sprintf("%s %s", issues.StatusEmoji(issue.Status), issues.StatusLabel(issue.Status)), Inline: boolPtr(true)},
		{Name: "Created", Value: discord.FormattedTimestampMention(issue.CreatedAt.Time.Unix(), discord.TimestampStyleRelative), Inline: boolPtr(true)},
	}
	if issue.CreatedBy != 0 {
		fields = append(fields, discord.EmbedField{Name: "By", Value: discord.UserMention(snowflake.ID(issue.CreatedBy)), Inline: boolPtr(true)})
	}
	if len(issue.Projects) > 0 {
		fields = append(fields, discord.EmbedField{Name: "Projects", Value: projectList(issue.Projects), Inline: boolPtr(true)})
	}
	if len(issue.Labels) > 0 {
		fields = append(fields, discord.EmbedField{Name: "Labels", Value: projectList(issue.Labels), Inline: boolPtr(true)})
	}
	if issue.SourceURL != nil {
		fields = append(fields, discord.EmbedField{Name: "From", Value: "[The message](" + *issue.SourceURL + ")", Inline: boolPtr(true)})
	}
	if issue.ClosedAt.Valid {
		fields = append(fields, discord.EmbedField{Name: "Closed", Value: discord.FormattedTimestampMention(issue.ClosedAt.Time.Unix(), discord.TimestampStyleRelative), Inline: boolPtr(true)})
	}

	var url string
	if base := strings.TrimSuffix(c.Config.OAuth.PublicURL, "/"); base != "" {
		url = fmt.Sprintf("%s/issues/%d", base, issue.ID)
	}
	// Discord has one colour per embed, so it is the first project's.
	var color int
	if len(issue.Projects) > 0 {
		color = issues.TagColor(issue.Projects[0])
	}
	return discord.Embed{
		Color:       color,
		URL:         url,
		Title:       fmt.Sprintf("#%d %s", issue.ID, issue.Title),
		Description: description,
		Fields:      fields,
		Timestamp:   timePtr(issue.UpdatedAt.Time),
	}
}

// projectList shows projects or labels like `bot` `website`.
func projectList(projects []string) string {
	quoted := make([]string, len(projects))
	for i, project := range projects {
		quoted[i] = "`" + strings.ReplaceAll(project, "`", "'") + "`"
	}
	return strings.Join(quoted, " ")
}

func boolPtr(b bool) *bool {
	return &b
}

func timePtr(t time.Time) *time.Time {
	return &t
}

func (c *commands) issueCreateCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	draft := bot.IssueDraft{
		Title:       data.String("title"),
		Description: data.String("description"),
		Projects:    issues.ParseTags(data.String("projects")),
		Labels:      issues.ParseTags(data.String("labels")),
		CreatedBy:   int64(e.User().ID),
		Actor:       bot.UserActor(e.User().ID),
	}
	if strings.TrimSpace(draft.Title) == "" && strings.TrimSpace(draft.Description) == "" {
		return e.CreateMessage(createMsg("An issue needs a title or a description."))
	}
	// The AI takes longer than the 3 seconds Discord waits for an answer.
	if err := e.DeferCreateMessage(issueFlags(data) == discord.MessageFlagEphemeral); err != nil {
		return err
	}

	issue, result, msg, err := c.CreateIssue(e.Ctx, draft)
	if msg != "" {
		_, err = e.UpdateInteractionResponse(updateMsg(msg))
		return err
	}
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to create issue", err))
		return err
	}
	_, err = e.UpdateInteractionResponse(c.createdIssueUpdate(issue, result, ""))
	return err
}

// createdIssueUpdate is the reply to a new issue: what the AI did, the issue and its Touch up button.
func (c *commands) createdIssueUpdate(issue dbsqlc.Issue, result bot.IssueAI, extra string) discord.MessageUpdate {
	content := "Issue created!" + extra
	if summary := result.Summary(); summary != "" {
		content += "\n-# " + summary
	}
	return c.issueMessageUpdate(issue, content)
}

func (c *commands) issueListCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	status, _ := data.OptString("status")
	project := strings.TrimPrefix(strings.TrimSpace(data.String("project")), "#")
	label := strings.TrimPrefix(strings.TrimSpace(data.String("label")), "#")

	var filter *string
	if issues.ValidStatus(status) {
		filter = &status
	}
	list, err := c.Database.ListIssues(e.Ctx, filter)
	if err != nil {
		return e.CreateMessage(createError("failed to list issues", err))
	}

	var sb strings.Builder
	shown := 0
	for _, issue := range list {
		// Without a status, list everything that still needs doing.
		if status == "" && issue.Status == issues.StatusClosed {
			continue
		}
		if project != "" && !slices.ContainsFunc(issue.Projects, func(p string) bool { return strings.EqualFold(p, project) }) {
			continue
		}
		if label != "" && !slices.ContainsFunc(issue.Labels, func(l string) bool { return strings.EqualFold(l, label) }) {
			continue
		}
		line := fmt.Sprintf("%s **#%d** %s", issues.StatusEmoji(issue.Status), issue.ID, issue.Title)
		if tags := append(slices.Clone(issue.Projects), issue.Labels...); len(tags) > 0 {
			line += " " + projectList(tags)
		}
		line += "\n"
		if sb.Len()+len(line) > 1900 {
			_, _ = fmt.Fprintf(&sb, "…and more, see the website for all of them.")
			break
		}
		sb.WriteString(line)
		shown++
	}
	if shown == 0 {
		return e.CreateMessage(issueReply(data, "No issues found."))
	}

	return e.CreateMessage(issueReply(data, "**Issues:**\n"+sb.String()))
}

func (c *commands) issueShowCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	issue, ok, err := c.issueFromOption(data, e)
	if !ok {
		return err
	}

	return e.CreateMessage(discord.MessageCreate{
		Embeds:     []discord.Embed{c.issueEmbed(issue)},
		Components: c.issueComponents(issue),
		Flags:      issueFlags(data),
	})
}

func (c *commands) issueCloseCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return c.setIssueStatus(data, e, issues.StatusClosed, "Issue closed!")
}

func (c *commands) issueReopenCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return c.setIssueStatus(data, e, issues.StatusOpen, "Issue reopened!")
}

func (c *commands) setIssueStatus(data discord.SlashCommandInteractionData, e *handler.CommandEvent, status string, content string) error {
	issue, ok, err := c.issueFromOption(data, e)
	if !ok {
		return err
	}
	if issue.Status == status {
		return e.CreateMessage(issueReply(data, fmt.Sprintf("Issue #%d is already %s.", issue.ID, strings.ToLower(issues.StatusLabel(status)))))
	}

	from := issue.Status
	issue, err = c.Database.SetIssueStatus(e.Ctx, dbsqlc.SetIssueStatusParams{
		ID:     issue.ID,
		Status: status,
	})
	if err != nil {
		return e.CreateMessage(createError("failed to update issue", err))
	}
	c.NotifyStatus(issue, from, bot.UserActor(e.User().ID))

	return e.CreateMessage(discord.MessageCreate{
		Content: content,
		Embeds:  []discord.Embed{c.issueEmbed(issue)},
		Flags:   issueFlags(data),
	})
}

// issueFromOption looks up the issue the issue option names. When it returns false, it already answered the interaction.
func (c *commands) issueFromOption(data discord.SlashCommandInteractionData, e *handler.CommandEvent) (dbsqlc.Issue, bool, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(data.String("issue")), "#"), 10, 64)
	if err != nil {
		return dbsqlc.Issue{}, false, e.CreateMessage(createMsg("Pick an issue from the list, or give its number."))
	}

	issue, err := c.Database.GetIssue(e.Ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbsqlc.Issue{}, false, e.CreateMessage(createMsg(fmt.Sprintf("Issue #%d doesn't exist.", id)))
	}
	if err != nil {
		return dbsqlc.Issue{}, false, e.CreateMessage(createError("failed to get issue", err))
	}
	return issue, true, nil
}

func (c *commands) issueAutocomplete(e *handler.AutocompleteEvent) error {
	// close only offers issues that aren't closed yet, reopen only the closed ones.
	var subCommand string
	if e.Data.SubCommandName != nil {
		subCommand = *e.Data.SubCommandName
	}
	var status *string
	if subCommand == "reopen" {
		s := issues.StatusClosed
		status = &s
	}

	query := strings.TrimPrefix(strings.TrimSpace(e.Data.String("issue")), "#")
	found, err := c.Database.SearchIssues(e.Ctx, dbsqlc.SearchIssuesParams{
		Status: status,
		Query:  query,
	})
	if err != nil {
		return err
	}

	choices := make([]discord.AutocompleteChoice, 0, len(found))
	for _, issue := range found {
		if subCommand == "close" && issue.Status == issues.StatusClosed {
			continue
		}
		name := fmt.Sprintf("#%d %s", issue.ID, issue.Title)
		if len(name) > 100 {
			name = name[:99] + "…"
		}
		choices = append(choices, discord.AutocompleteChoiceString{
			Name:  name,
			Value: strconv.FormatInt(issue.ID, 10),
		})
	}
	return e.AutocompleteResult(choices)
}

var createIssueMessageCommand = discord.MessageCommandCreate{
	Name: "create-issue",
	IntegrationTypes: []discord.ApplicationIntegrationType{
		discord.ApplicationIntegrationTypeUserInstall,
	},
	Contexts: []discord.InteractionContextType{
		discord.InteractionContextTypeGuild,
		discord.InteractionContextTypeBotDM,
		discord.InteractionContextTypePrivateChannel,
	},
}

// issueMessageCommand opens a form to create an issue from a message, with its text as the description. The title is
// left empty, so the AI names it, and files can be added.
func (c *commands) issueMessageCommand(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	message := data.TargetMessage()
	content := strings.TrimSpace(message.Content)
	// The form doesn't carry the message's attachments, so keep them until it is sent.
	c.RememberAttachments(message.ID, message.Attachments)

	titleInput := discord.NewShortTextInput("title").
		WithMaxLength(issues.MaxTitle).
		WithRequired(false)
	if c.AI != nil {
		titleInput = titleInput.WithPlaceholder("Leave empty and the AI names it")
	} else {
		titleInput = titleInput.WithPlaceholder("Leave empty to use the first line")
	}

	components := []discord.LayoutComponent{
		discord.NewLabel("Title", titleInput),
		discord.NewLabel("Description", discord.NewParagraphTextInput("description").
			WithMaxLength(issues.MaxDescription-200).
			WithRequired(false).
			WithValue(truncate(content, issues.MaxDescription-200))),
		discord.NewLabel("Projects", discord.NewShortTextInput("projects").
			WithMaxLength(500).
			WithRequired(false).
			WithPlaceholder("Separated by commas, like bot, website")),
		discord.NewLabel("Labels", discord.NewShortTextInput("labels").
			WithMaxLength(500).
			WithRequired(false).
			WithPlaceholder("What kind of issue it is, like bug or feature")),
		// Forms can have at most 5 parts, so the note about the message's attachments is the description of Files.
		discord.NewLabel("Files", discord.FileUploadComponent{
			CustomID:  "files",
			MinValues: intPtr(0),
			MaxValues: 10,
		}).WithDescription(attachmentsDescription(message.Attachments, "issue")),
	}

	return e.Modal(discord.ModalCreate{
		CustomID:   fmt.Sprintf("/create-issue/%s/%s", e.Channel().ID(), message.ID),
		Title:      "Create Issue",
		Components: components,
	})
}

func (c *commands) issueCreateModal(e *handler.ModalEvent) error {
	messageID, err := snowflake.Parse(e.Vars["message_id"])
	if err != nil {
		return e.CreateMessage(createError("invalid message ID", err))
	}
	// Link back to the message the issue came from.
	link := messageLink(e.GuildID(), e.Vars["channel_id"], e.Vars["message_id"])
	draft := bot.IssueDraft{
		Title:       e.Data.Text("title"),
		Description: e.Data.Text("description"),
		Projects:    issues.ParseTags(e.Data.Text("projects")),
		Labels:      issues.ParseTags(e.Data.Text("labels")),
		CreatedBy:   int64(e.User().ID),
		Actor:       bot.UserActor(e.User().ID),
		SourceURL:   &link,
	}
	// The AI and saving the files take longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(true); err != nil {
		return err
	}

	issue, result, msg, err := c.CreateIssue(e.Ctx, draft)
	if msg != "" {
		_, err = e.UpdateInteractionResponse(updateMsg(msg))
		return err
	}
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to create issue", err))
		return err
	}

	var extra string
	attachments := append(c.TakeAttachments(messageID), uploadedFiles(e.Data, "files")...)
	if len(attachments) > 0 {
		saved, failed := c.SaveAttachments(e.Ctx, bot.IssueOwner(issue.ID), attachments)
		extra = attachmentSummary(saved, failed)
	}
	_, err = e.UpdateInteractionResponse(c.createdIssueUpdate(issue, result, extra))
	return err
}

// uploadedFiles are the files added to a form's file upload.
func uploadedFiles(data discord.ModalSubmitInteractionData, customID string) []discord.Attachment {
	component, ok := data.Component(customID)
	if !ok {
		return nil
	}
	upload, ok := component.(discord.FileUploadComponent)
	if !ok {
		return nil
	}
	files := make([]discord.Attachment, 0, len(upload.Values))
	for _, id := range upload.Values {
		if file, ok := data.Resolved.Attachments[id]; ok {
			files = append(files, file)
		}
	}
	return files
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// Cut on a rune boundary, so the text stays valid UTF-8.
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
