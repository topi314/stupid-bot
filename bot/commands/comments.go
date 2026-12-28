package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"

	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

var issueCommentSubCommand = discord.ApplicationCommandOptionSubCommand{
	Name:        "comment",
	Description: "Comments on an issue",
	Options: []discord.ApplicationCommandOption{
		issueOption,
		discord.ApplicationCommandOptionString{
			Name:        "text",
			Description: "The comment",
			MaxLength:   intPtr(issues.MaxDescription),
		},
		discord.ApplicationCommandOptionAttachment{
			Name:        "file",
			Description: "A file to add to the comment",
		},
		privateOption,
	},
}

var addToIssueMessageCommand = discord.MessageCommandCreate{
	Name: "add-to-issue",
	IntegrationTypes: []discord.ApplicationIntegrationType{
		discord.ApplicationIntegrationTypeUserInstall,
	},
	Contexts: []discord.InteractionContextType{
		discord.InteractionContextTypeGuild,
		discord.InteractionContextTypeBotDM,
		discord.InteractionContextTypePrivateChannel,
	},
}

func (c *commands) issueCommentCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	issue, ok, err := c.issueFromOption(data, e)
	if !ok {
		return err
	}
	text := strings.TrimSpace(data.String("text"))
	file, hasFile := data.OptAttachment("file")
	if text == "" && !hasFile {
		return e.CreateMessage(createMsg("A comment needs some text or a file."))
	}

	// Saving the file can take longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(issueFlags(data) == discord.MessageFlagEphemeral); err != nil {
		return err
	}
	comment, err := c.addComment(e.Ctx, issue.ID, text, e.User().ID, nil)
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to add comment", err))
		return err
	}

	content := fmt.Sprintf("Commented on #%d %s.", issue.ID, issue.Title)
	var saved int
	if hasFile {
		var failed []string
		saved, failed = c.SaveAttachments(e.Ctx, bot.CommentOwner(comment.ID), []discord.Attachment{file})
		content += attachmentSummary(saved, failed)
	}
	c.NotifyComment(issue, comment, saved, bot.UserActor(e.User().ID))
	_, err = e.UpdateInteractionResponse(updateMsg(content))
	return err
}

// addToIssueCommand opens a form to add a message to an issue as a comment, with its attachments.
func (c *commands) addToIssueCommand(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	all, err := c.Database.ListIssues(e.Ctx, nil)
	if err != nil {
		return e.CreateMessage(createError("failed to list issues", err))
	}
	// A select menu takes at most 25 options. ListIssues sorts the ones in progress first, then the open ones.
	var options []discord.StringSelectMenuOption
	for _, issue := range all {
		if issue.Status == issues.StatusClosed || len(options) == 25 {
			break
		}
		options = append(options, discord.NewStringSelectMenuOption(truncate(fmt.Sprintf("#%d %s", issue.ID, issue.Title), 100), strconv.FormatInt(issue.ID, 10)).
			WithDescription(issues.StatusLabel(issue.Status)))
	}
	if len(options) == 0 {
		return e.CreateMessage(createMsg("There are no open issues to add this to."))
	}

	message := data.TargetMessage()
	// The form doesn't carry the message's attachments, so keep them until it is sent.
	c.RememberAttachments(message.ID, message.Attachments)

	components := []discord.LayoutComponent{
		discord.NewLabel("Issue", discord.NewStringSelectMenu("issue", "Pick an issue", options...)),
		discord.NewLabel("Comment", discord.NewParagraphTextInput("comment").
			WithMaxLength(issues.MaxDescription-200).
			WithRequired(len(message.Attachments) == 0).
			WithValue(truncate(strings.TrimSpace(message.Content), issues.MaxDescription-200))),
	}
	if note, ok := attachmentNote(message.Attachments, "comment"); ok {
		components = append(components, note)
	}

	return e.Modal(discord.ModalCreate{
		CustomID:   fmt.Sprintf("/add-to-issue/%s/%s", e.Channel().ID(), message.ID),
		Title:      "Add to Issue",
		Components: components,
	})
}

func (c *commands) addToIssueModal(e *handler.ModalEvent) error {
	values := e.Data.StringValues("issue")
	if len(values) == 0 {
		return e.CreateMessage(createMsg("Pick an issue."))
	}
	issueID, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil {
		return e.CreateMessage(createError("invalid issue", err))
	}
	messageID, err := snowflake.Parse(e.Vars["message_id"])
	if err != nil {
		return e.CreateMessage(createError("invalid message ID", err))
	}

	// Saving the attachments can take longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(true); err != nil {
		return err
	}

	issue, err := c.Database.GetIssue(e.Ctx, issueID)
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to get issue", err))
		return err
	}

	text := strings.TrimSpace(e.Data.Text("comment"))
	link := messageLink(e.GuildID(), e.Vars["channel_id"], e.Vars["message_id"])
	comment, err := c.addComment(e.Ctx, issue.ID, text, e.User().ID, &link)
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to add comment", err))
		return err
	}

	content := fmt.Sprintf("Added to #%d %s.", issue.ID, issue.Title)
	var saved int
	if attachments := c.TakeAttachments(messageID); len(attachments) > 0 {
		var failed []string
		saved, failed = c.SaveAttachments(e.Ctx, bot.CommentOwner(comment.ID), attachments)
		content += attachmentSummary(saved, failed)
	}
	c.NotifyComment(issue, comment, saved, bot.UserActor(e.User().ID))
	_, err = e.UpdateInteractionResponse(updateMsg(content))
	return err
}

// addComment comments on an issue, which counts as updating it. sourceURL links to the Discord message it was made from,
// if any.
func (c *commands) addComment(ctx context.Context, issueID int64, text string, author snowflake.ID, sourceURL *string) (dbsqlc.IssueComment, error) {
	comment, err := c.Database.CreateComment(ctx, dbsqlc.CreateCommentParams{
		IssueID:   issueID,
		Content:   text,
		AuthorID:  int64(author),
		SourceURL: sourceURL,
	})
	if err != nil {
		return dbsqlc.IssueComment{}, err
	}
	if err = c.Database.TouchIssue(ctx, issueID); err != nil {
		return dbsqlc.IssueComment{}, err
	}
	return comment, nil
}

// attachmentsDescription says the message's attachments are saved with what the form creates, for the description of its
// Files field. It is empty when the message has none.
func attachmentsDescription(attachments []discord.Attachment, what string) string {
	switch len(attachments) {
	case 0:
		return ""
	case 1:
		return truncate(fmt.Sprintf("📎 %s from the message is saved with the %s too.", attachments[0].Filename, what), 100)
	default:
		return fmt.Sprintf("📎 The message's %d attachments are saved with the %s too.", len(attachments), what)
	}
}

// attachmentNote is a line for a form saying the message's attachments are saved with what it creates.
func attachmentNote(attachments []discord.Attachment, what string) (discord.LayoutComponent, bool) {
	switch len(attachments) {
	case 0:
		return nil, false
	case 1:
		return discord.NewTextDisplay(fmt.Sprintf("📎 The message's attachment **%s** is saved with the %s too.", attachments[0].Filename, what)), true
	default:
		return discord.NewTextDisplay(fmt.Sprintf("📎 The message's %d attachments are saved with the %s too.", len(attachments), what)), true
	}
}

// messageLink links to a message, in a server or a DM.
func messageLink(guildID *snowflake.ID, channelID string, messageID string) string {
	guild := "@me"
	if guildID != nil {
		guild = guildID.String()
	}
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guild, channelID, messageID)
}
