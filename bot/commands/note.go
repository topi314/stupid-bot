package commands

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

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

	var flags discord.MessageFlags
	if private {
		flags = discord.MessageFlagEphemeral
	}

	content := note.Content
	var files []*discord.File
	if len(content) > 2000 {
		content = "Note is too long to display, here is the content as a file."
		files = []*discord.File{
			{
				Name:   "note.txt",
				Reader: bytes.NewReader([]byte(note.Content)),
			},
		}
	}

	return e.CreateMessage(discord.MessageCreate{
		Content: content,
		Files:   files,
		Flags:   flags,
	})
}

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
	return e.Modal(discord.ModalCreate{
		CustomID: fmt.Sprintf("/notes/create/message/%s", data.TargetID()),
		Title:    "Create Note",
		Components: []discord.LayoutComponent{
			discord.NewLabel("Name", discord.NewShortTextInput("name")),
			discord.NewLabel("Content", discord.NewParagraphTextInput("content").WithValue(data.TargetMessage().Content)),
		},
	})
}

func (c *commands) noteCreateMessageModal(e *handler.ModalEvent) error {
	if _, err := c.Database.CreateNote(e.Ctx, dbsqlc.CreateNoteParams{
		Name:      e.Data.Text("name"),
		Content:   e.Data.Text("content"),
		GuildID:   guildID(e.GuildID()),
		ChannelID: int64(e.Channel().ID()),
	}); err != nil {
		return e.CreateMessage(createError("failed to create note", err))
	}

	return e.CreateMessage(createMsg("Note created from message!"))
}

func (c *commands) notesUserCommand(data discord.UserCommandInteractionData, e *handler.CommandEvent) error {
	userID := int64(data.TargetID())

	notes, err := c.Database.ListNotes(e.Ctx, dbsqlc.ListNotesParams{
		UserID: &userID,
	})
	if err != nil {
		return e.CreateMessage(createError("failed to get notes", err))
	}

	return e.CreateMessage(createMsg(formatNotes(notes)))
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
	if err := c.Database.DeleteNoteByName(e.Ctx, data.String("name")); err != nil {
		return e.CreateMessage(createError("failed to delete note", err))
	}

	return e.CreateMessage(createMsg("Note deleted!"))
}

func (c *commands) noteListCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var params dbsqlc.ListNotesParams
	if currentGuild, ok := data.OptBool("current-guild"); ok && currentGuild && e.GuildID() != nil {
		id := int64(*e.GuildID())
		params.GuildID = &id
	}
	if channel, ok := data.OptChannel("channel"); ok {
		id := int64(channel.ID)
		params.ChannelID = &id
	}
	if user, ok := data.OptUser("user"); ok {
		id := int64(user.ID)
		params.UserID = &id
	}

	notes, err := c.Database.ListNotes(e.Ctx, params)
	if err != nil {
		return e.CreateMessage(createError("failed to get notes", err))
	}

	return e.CreateMessage(createMsg(formatNotes(notes)))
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

	notes, err := c.Database.SearchNotes(e.Ctx, params)
	if err != nil {
		return e.CreateMessage(createError("failed to search notes", err))
	}

	return e.CreateMessage(createMsg(formatNotes(notes)))
}

func guildID(id *snowflake.ID) int64 {
	if id == nil {
		return 0
	}
	return int64(*id)
}

func formatNotes(notes []dbsqlc.Note) string {
	if len(notes) == 0 {
		return "No notes found."
	}

	var sb strings.Builder
	sb.WriteString("**Notes:**\n")
	for _, note := range notes {
		_, _ = fmt.Fprintf(&sb, "%s: %s\n", note.Name, note.Content)
	}
	return sb.String()
}
