package commands

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/stupid-bot/stupidbot"
)

func (r *router) noteCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	name := data.String("name")
	private, ok := data.OptBool("private")
	if !ok {
		private = true
	}

	note, err := r.Database.GetNoteByName(e.Ctx, name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return e.CreateMessage(createMsg("note not found"))
		}
		return e.CreateMessage(createError("failed to get note", err))
	}

	var flags discord.MessageFlags
	if private {
		flags = discord.MessageFlagEphemeral
	}
	return e.CreateMessage(discord.MessageCreate{
		Content: note.Content,
		Flags:   flags,
	})
}

func (r *router) noteUserCommand(data discord.UserCommandInteractionData, e *handler.CommandEvent) error {
	return e.Modal(discord.ModalCreate{
		CustomID: fmt.Sprintf("/notes/create/user/%s", data.TargetID()),
		Title:    "Create Note",
		Components: []discord.ContainerComponent{
			discord.NewActionRow(
				discord.NewShortTextInput("name", "Name"),
			),
			discord.NewActionRow(
				discord.NewParagraphTextInput("content", "Content"),
			),
		},
	})
}

func (r *router) noteCreateUserModal(e *handler.ModalEvent) error {
	name := e.Data.Text("name")
	content := e.Data.Text("content")
	userID := e.Vars["user_id"]

	var guildID snowflake.ID
	if e.GuildID() != nil {
		guildID = *e.GuildID()
	}

	if err := r.Database.CreateNote(e.Ctx, stupidbot.Note{
		Name:      name,
		Content:   content,
		GuildID:   guildID,
		ChannelID: e.Channel().ID(),
		UserID:    snowflake.MustParse(userID),
	}); err != nil {
		return e.CreateMessage(createError("failed to create note", err))
	}

	return e.CreateMessage(createMsg("Note created for user!"))
}

func (r *router) noteMessageCommand(data discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	return e.Modal(discord.ModalCreate{
		CustomID: fmt.Sprintf("/notes/create/message/%s", data.TargetID()),
		Title:    "Create Note",
		Components: []discord.ContainerComponent{
			discord.NewActionRow(
				discord.NewParagraphTextInput("name", "Name"),
			),
		},
	})
}

func (r *router) noteCreateMessageModal(e *handler.ModalEvent) error {
	name := e.Data.Text("name")
	messageID := e.Vars["message_id"]

	message, err := r.Client.Rest().GetMessage(e.Channel().ID(), snowflake.MustParse(messageID))
	if err != nil {
		return e.CreateMessage(createError("failed to get message", err))
	}

	var guildID snowflake.ID
	if e.GuildID() != nil {
		guildID = *e.GuildID()
	}

	if err = r.Database.CreateNote(e.Ctx, stupidbot.Note{
		Name:      name,
		Content:   message.Content,
		GuildID:   guildID,
		ChannelID: e.Channel().ID(),
	}); err != nil {
		return e.CreateMessage(createError("failed to create note", err))
	}

	return e.CreateMessage(createMsg("Note created from message!"))
}

func (r *router) notesUserCommand(data discord.UserCommandInteractionData, e *handler.CommandEvent) error {
	userID := data.TargetID()

	notes, err := r.Database.GetNotes(e.Ctx, nil, nil, &userID)
	if err != nil {
		return e.CreateMessage(createError("failed to get notes", err))
	}

	content := "**Notes:**\n"
	for _, note := range notes {
		content += fmt.Sprintf("%s: %s\n", note.Name, note.Content)
	}

	return e.CreateMessage(createMsg(content))
}

func (r *router) noteCreateCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	name := data.String("name")
	content := data.String("content")
	user := data.User("user")

	var guildID snowflake.ID
	if e.GuildID() != nil {
		guildID = *e.GuildID()
	}

	if err := r.Database.CreateNote(e.Ctx, stupidbot.Note{
		Name:      name,
		Content:   content,
		GuildID:   guildID,
		ChannelID: e.Channel().ID(),
		UserID:    user.ID,
	}); err != nil {
		return e.CreateMessage(createError("failed to create note", err))
	}

	return e.CreateMessage(createMsg("Note created!"))
}

func (r *router) noteDeleteCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	name := data.String("name")

	if err := r.Database.DeleteNoteByName(e.Ctx, name); err != nil {
		return e.CreateMessage(createError("failed to delete note", err))
	}

	return e.CreateMessage(createMsg("Note deleted!"))
}

func (r *router) noteListCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var guildID *snowflake.ID
	if currentGuild, ok := data.OptBool("current-guild"); ok && currentGuild {
		guildID = e.GuildID()
	}

	var channelID *snowflake.ID
	if channel, ok := data.OptChannel("channel"); ok {
		channelID = &channel.ID
	}

	var userID *snowflake.ID
	if user, ok := data.OptUser("user"); ok {
		userID = &user.ID
	}

	notes, err := r.Database.GetNotes(e.Ctx, guildID, channelID, userID)
	if err != nil {
		return e.CreateMessage(createError("failed to get notes", err))
	}

	content := "**Notes:**\n"
	for _, note := range notes {
		content += fmt.Sprintf("%s: %s\n", note.Name, note.Content)
	}

	return e.CreateMessage(createMsg(content))
}

func (r *router) noteSearchCommand(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	return e.CreateMessage(discord.MessageCreate{
		Content: "Note!",
	})
}
