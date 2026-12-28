package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

func (c *commands) noteCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	name := data.String("name")
	private, ok := data.OptBool("private")
	if !ok {
		private = true
	}

	note, err := c.Database.GetNoteByName(e.Ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return e.CreateMessage(createMsg("note not found"))
		}
		return e.CreateMessage(createError("failed to get note", err))
	}

	return c.sendNote(e.Ctx, e, note, private)
}

// noteResponder answers an interaction with a note, a command or a component.
type noteResponder interface {
	DeferCreateMessage(ephemeral bool, opts ...rest.RequestOpt) error
	UpdateInteractionResponse(messageUpdate discord.MessageUpdate, opts ...rest.RequestOpt) (*discord.Message, error)
}

// sendNote answers with a note's text and files.
func (c *commands) sendNote(ctx context.Context, e noteResponder, note dbsqlc.Note, private bool) error {
	// Sending the attachments along can take longer than the 3 seconds Discord waits for an answer.
	if err := e.DeferCreateMessage(private); err != nil {
		return err
	}
	content := note.Content
	var files []*discord.File
	if len(content) > 2000 {
		content = "Note is too long to display, here is the content as a file."
		files = append(files, &discord.File{
			Name:   "note.txt",
			Reader: bytes.NewReader([]byte(note.Content)),
		})
	}

	attachments, err := c.Database.ListNoteAttachments(ctx, []int64{note.ID})
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to get the note's attachments", err))
		return err
	}
	var size int64
	var left []string
	for _, attachment := range attachments {
		// Discord takes at most 10 files and 10 MB per message from a bot.
		if len(files) >= 10 || size+attachment.Size > maxUploadSize {
			left = append(left, attachment.Filename)
			continue
		}
		file, err := c.OpenAttachment(attachment.ID)
		if err != nil {
			left = append(left, attachment.Filename)
			continue
		}
		defer func() {
			_ = file.Close()
		}()
		size += attachment.Size
		files = append(files, &discord.File{Name: attachment.Filename, Reader: file})
	}
	if len(left) > 0 {
		content += fmt.Sprintf("\n-# %d more attachments are too big for Discord, see the website: %s", len(left), strings.Join(left, ", "))
	}

	_, err = e.UpdateInteractionResponse(discord.MessageUpdate{
		Content: &content,
		Files:   files,
	})
	return err
}

// maxUploadSize is how much a bot can upload with one message.
const maxUploadSize = 10 << 20

func (c *commands) noteAutocomplete(e *handler.AutocompleteEvent) error {
	names, err := c.Database.SearchNoteNames(e.Ctx, e.Data.String("name"))
	if err != nil {
		return err
	}

	choices := make([]discord.AutocompleteChoice, 0, len(names))
	for _, name := range names {
		choices = append(choices, discord.AutocompleteChoiceString{
			Name:  name,
			Value: name,
		})
	}
	return e.AutocompleteResult(choices)
}

func (c *commands) noteUserCommand(data discord.UserCommandInteractionData, e *handler.CommandEvent) error {
	return e.Modal(discord.ModalCreate{
		CustomID: fmt.Sprintf("/notes/create/user/%s", data.TargetID()),
		Title:    "Create Note",
		Components: []discord.LayoutComponent{
			discord.NewLabel("Name", discord.NewShortTextInput("name")),
			discord.NewLabel("Content", discord.NewParagraphTextInput("content")),
		},
	})
}

func (c *commands) noteCreateUserModal(e *handler.ModalEvent) error {
	userID, err := snowflake.Parse(e.Vars["user_id"])
	if err != nil {
		return e.CreateMessage(createError("invalid user ID", err))
	}

	if _, err = c.Database.CreateNote(e.Ctx, dbsqlc.CreateNoteParams{
		Name:      e.Data.Text("name"),
		Content:   e.Data.Text("content"),
		GuildID:   guildID(e.GuildID()),
		ChannelID: int64(e.Channel().ID()),
		UserID:    int64(userID),
	}); err != nil {
		return e.CreateMessage(createError("failed to create note", err))
	}

	return e.CreateMessage(createMsg("Note created for user!"))
}

func (c *commands) noteMessageCommand(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	message := data.TargetMessage()
	// The form doesn't carry the message's attachments, so keep them until it is sent.
	c.RememberAttachments(message.ID, message.Attachments)

	components := []discord.LayoutComponent{
		discord.NewLabel("Name", discord.NewShortTextInput("name")),
		// A message of only attachments needs no text.
		discord.NewLabel("Content", discord.NewParagraphTextInput("content").
			WithValue(message.Content).
			WithRequired(len(message.Attachments) == 0)),
	}
	if note, ok := attachmentNote(message.Attachments, "note"); ok {
		components = append(components, note)
	}

	return e.Modal(discord.ModalCreate{
		CustomID:   fmt.Sprintf("/notes/create/message/%s", message.ID),
		Title:      "Create Note",
		Components: components,
	})
}

func (c *commands) noteCreateMessageModal(e *handler.ModalEvent) error {
	messageID, err := snowflake.Parse(e.Vars["message_id"])
	if err != nil {
		return e.CreateMessage(createError("invalid message ID", err))
	}

	// Saving the attachments can take longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(true); err != nil {
		return err
	}

	note, err := c.Database.CreateNote(e.Ctx, dbsqlc.CreateNoteParams{
		Name:      e.Data.Text("name"),
		Content:   e.Data.Text("content"),
		GuildID:   guildID(e.GuildID()),
		ChannelID: int64(e.Channel().ID()),
	})
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to create note", err))
		return err
	}

	content := "Note created from message!"
	if attachments := c.TakeAttachments(messageID); len(attachments) > 0 {
		saved, failed := c.SaveAttachments(e.Ctx, bot.NoteOwner(note.ID), attachments)
		content += attachmentSummary(saved, failed)
	}
	_, err = e.UpdateInteractionResponse(updateMsg(content))
	return err
}

// attachmentSummary says how saving a message's attachments went.
func attachmentSummary(saved int, failed []string) string {
	summary := fmt.Sprintf(" Saved %d attachments.", saved)
	if saved == 1 {
		summary = " Saved 1 attachment."
	}
	if len(failed) > 0 {
		summary += fmt.Sprintf(" Couldn't save %s.", strings.Join(failed, ", "))
	}
	return summary
}

func (c *commands) notesUserCommand(data discord.UserCommandInteractionData, e *handler.CommandEvent) error {
	userID := int64(data.TargetID())

	return c.noteList(e, "for "+data.TargetUser().Mention(), func(ctx context.Context) ([]dbsqlc.Note, error) {
		return c.Database.ListNotes(ctx, dbsqlc.ListNotesParams{UserID: &userID})
	})
}

func (c *commands) noteCreateCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var userID int64
	if user, ok := data.OptUser("user"); ok {
		userID = int64(user.ID)
	}

	if _, err := c.Database.CreateNote(e.Ctx, dbsqlc.CreateNoteParams{
		Name:      data.String("name"),
		Content:   data.String("content"),
		GuildID:   guildID(e.GuildID()),
		ChannelID: int64(e.Channel().ID()),
		UserID:    userID,
	}); err != nil {
		return e.CreateMessage(createError("failed to create note", err))
	}

	return e.CreateMessage(createMsg("Note created!"))
}

func (c *commands) noteDeleteCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	note, err := c.Database.GetNoteByName(e.Ctx, data.String("name"))
	if errors.Is(err, pgx.ErrNoRows) {
		return e.CreateMessage(createMsg("note not found"))
	}
	if err != nil {
		return e.CreateMessage(createError("failed to get note", err))
	}

	attachments, err := c.Database.ListNoteAttachments(e.Ctx, []int64{note.ID})
	if err != nil {
		return e.CreateMessage(createError("failed to get the note's attachments", err))
	}
	if _, err = c.Database.DeleteNote(e.Ctx, note.ID); err != nil {
		return e.CreateMessage(createError("failed to delete note", err))
	}
	c.DeleteAttachmentFiles(attachments)

	return e.CreateMessage(createMsg("Note deleted!"))
}

func (c *commands) noteListCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var params dbsqlc.ListNotesParams
	var filters []string
	if currentGuild, ok := data.OptBool("current-guild"); ok && currentGuild && e.GuildID() != nil {
		id := int64(*e.GuildID())
		params.GuildID = &id
		filters = append(filters, "in this server")
	}
	if channel, ok := data.OptChannel("channel"); ok {
		id := int64(channel.ID)
		params.ChannelID = &id
		filters = append(filters, "in "+discord.ChannelMention(channel.ID))
	}
	if user, ok := data.OptUser("user"); ok {
		id := int64(user.ID)
		params.UserID = &id
		filters = append(filters, "for "+user.Mention())
	}
	return c.noteList(e, strings.Join(filters, " · "), func(ctx context.Context) ([]dbsqlc.Note, error) {
		return c.Database.ListNotes(ctx, params)
	})
}

func (c *commands) noteSearchCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var params dbsqlc.SearchNotesParams
	if name, ok := data.OptString("name"); ok {
		params.Name = &name
	}
	if content, ok := data.OptString("content"); ok {
		params.Content = &content
	}
	if guild, ok := data.OptString("guild"); ok {
		id, err := snowflake.Parse(guild)
		if err != nil {
			return e.CreateMessage(createError("invalid guild ID", err))
		}
		gID := int64(id)
		params.GuildID = &gID
	}
	if channel, ok := data.OptChannel("channel"); ok {
		id := int64(channel.ID)
		params.ChannelID = &id
	}
	if user, ok := data.OptUser("user"); ok {
		id := int64(user.ID)
		params.UserID = &id
	}

	if params == (dbsqlc.SearchNotesParams{}) {
		return e.CreateMessage(createMsg("at least one of name, content, guild, channel or user must be provided"))
	}

	var filters []string
	if params.Name != nil {
		filters = append(filters, fmt.Sprintf("named like “%s”", *params.Name))
	}
	if params.Content != nil {
		filters = append(filters, fmt.Sprintf("with “%s”", *params.Content))
	}
	if params.ChannelID != nil {
		filters = append(filters, "in "+discord.ChannelMention(snowflake.ID(*params.ChannelID)))
	}
	if params.UserID != nil {
		filters = append(filters, "for "+discord.UserMention(snowflake.ID(*params.UserID)))
	}
	if params.GuildID != nil {
		filters = append(filters, "in a server")
	}
	return c.noteList(e, strings.Join(filters, " · "), func(ctx context.Context) ([]dbsqlc.Note, error) {
		return c.Database.SearchNotes(ctx, params)
	})
}

func guildID(id *snowflake.ID) int64 {
	if id == nil {
		return 0
	}
	return int64(*id)
}
