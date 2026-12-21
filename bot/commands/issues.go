package commands

import (
	"errors"
	"fmt"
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
					Description: "What the issue is about",
					Required:    true,
					MaxLength:   intPtr(issues.MaxTitle),
				},
				discord.ApplicationCommandOptionString{
					Name:        "description",
					Description: "More details",
					MaxLength:   intPtr(issues.MaxDescription),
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
	if issue.ClosedAt.Valid {
		fields = append(fields, discord.EmbedField{Name: "Closed", Value: discord.FormattedTimestampMention(issue.ClosedAt.Time.Unix(), discord.TimestampStyleRelative), Inline: boolPtr(true)})
	}

	var url string
	if base := strings.TrimSuffix(c.Config.OAuth.PublicURL, "/"); base != "" {
		url = fmt.Sprintf("%s/issues/%d", base, issue.ID)
	}
	return discord.Embed{
		URL:         url,
		Title:       fmt.Sprintf("#%d %s", issue.ID, issue.Title),
		Description: description,
		Fields:      fields,
		Timestamp:   timePtr(issue.UpdatedAt.Time),
	}
}

func boolPtr(b bool) *bool {
	return &b
}

func timePtr(t time.Time) *time.Time {
	return &t
}

func (c *commands) issueCreateCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	title, description, msg := issues.Validate(data.String("title"), data.String("description"))
	if msg != "" {
		return e.CreateMessage(createMsg(msg))
	}

	issue, err := c.Database.CreateIssue(e.Ctx, dbsqlc.CreateIssueParams{
		Title:       title,
		Description: description,
		CreatedBy:   int64(e.User().ID),
	})
	if err != nil {
		return e.CreateMessage(createError("failed to create issue", err))
	}

	return e.CreateMessage(discord.MessageCreate{
		Content: "Issue created!",
		Embeds:  []discord.Embed{c.issueEmbed(issue)},
		Flags:   issueFlags(data),
	})
}

func (c *commands) issueListCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	status, _ := data.OptString("status")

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
		line := fmt.Sprintf("%s **#%d** %s\n", issues.StatusEmoji(issue.Status), issue.ID, issue.Title)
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
		Embeds: []discord.Embed{c.issueEmbed(issue)},
		Flags:  issueFlags(data),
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

	issue, err = c.Database.SetIssueStatus(e.Ctx, dbsqlc.SetIssueStatusParams{
		ID:     issue.ID,
		Status: status,
	})
	if err != nil {
		return e.CreateMessage(createError("failed to update issue", err))
	}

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

// issueMessageCommand opens a form to create an issue from a message, with its first line as the title and its text as
// the description.
func (c *commands) issueMessageCommand(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	message := data.TargetMessage()
	content := strings.TrimSpace(message.Content)
	// The form doesn't carry the message's attachments, so keep them until it is sent.
	c.RememberAttachments(message.ID, message.Attachments)

	title, _, _ := strings.Cut(content, "\n")
	title = truncate(strings.TrimSpace(title), issues.MaxTitle)
	description := truncate(content, issues.MaxDescription-200)

	components := []discord.LayoutComponent{
		discord.NewLabel("Title", discord.NewShortTextInput("title").
			WithMaxLength(issues.MaxTitle).
			WithValue(title)),
		discord.NewLabel("Description", discord.NewParagraphTextInput("description").
			WithMaxLength(issues.MaxDescription-200).
			WithRequired(false).
			WithValue(description)),
	}
	if note, ok := attachmentNote(message.Attachments, "issue"); ok {
		components = append(components, note)
	}

	return e.Modal(discord.ModalCreate{
		CustomID:   fmt.Sprintf("/create-issue/%s/%s", e.Channel().ID(), message.ID),
		Title:      "Create Issue",
		Components: components,
	})
}

func (c *commands) issueCreateModal(e *handler.ModalEvent) error {
	title, description, msg := issues.Validate(e.Data.Text("title"), e.Data.Text("description"))
	if msg != "" {
		return e.CreateMessage(createMsg(msg))
	}

	// Link back to the message the issue came from.
	link := messageLink(e.GuildID(), e.Vars["channel_id"], e.Vars["message_id"])
	if description == "" {
		description = "From " + link
	} else {
		description += "\n\nFrom " + link
	}

	messageID, err := snowflake.Parse(e.Vars["message_id"])
	if err != nil {
		return e.CreateMessage(createError("invalid message ID", err))
	}
	// Saving the attachments can take longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(true); err != nil {
		return err
	}

	issue, err := c.Database.CreateIssue(e.Ctx, dbsqlc.CreateIssueParams{
		Title:       title,
		Description: description,
		CreatedBy:   int64(e.User().ID),
	})
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to create issue", err))
		return err
	}

	content := "Issue created!"
	if attachments := c.TakeAttachments(messageID); len(attachments) > 0 {
		saved, failed := c.SaveAttachments(e.Ctx, bot.IssueOwner(issue.ID), attachments)
		content += attachmentSummary(saved, failed)
	}
	embeds := []discord.Embed{c.issueEmbed(issue)}
	_, err = e.UpdateInteractionResponse(discord.MessageUpdate{
		Content: &content,
		Embeds:  &embeds,
	})
	return err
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
