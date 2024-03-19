package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/handler/middleware"
	"github.com/topi314/stupid-bot/stupidbot"
)

type router struct {
	*stupidbot.Bot
}

func Router(bot *stupidbot.Bot) handler.Router {
	ro := &router{Bot: bot}

	r := handler.New()
	r.Use(middleware.Go)
	r.Command("/ping", ro.pingCommand)
	r.Route("/note", func(r handler.Router) {
		r.SlashCommand("/", ro.noteCommand)
		r.UserCommand("/", ro.noteUserCommand)
		r.MessageCommand("/", ro.noteMessageCommand)
	})
	r.Route("/notes", func(r handler.Router) {
		r.UserCommand("/", ro.notesUserCommand)
		r.Route("/create", func(r handler.Router) {
			r.SlashCommand("/", ro.noteCreateCommand)
			r.Modal("/user/{user_id}", ro.noteCreateUserModal)
			r.Modal("/message/{message_id}", ro.noteCreateMessageModal)
		})
		r.SlashCommand("/delete", ro.noteDeleteCommand)
		r.SlashCommand("/list", ro.noteListCommand)
		r.SlashCommand("/search", ro.noteSearchCommand)
	})

	return r
}

func createMsg(content string) discord.MessageCreate {
	return discord.MessageCreate{
		Content: content,
		Flags:   discord.MessageFlagEphemeral,
	}
}

func createError(content string, err error) discord.MessageCreate {
	return discord.MessageCreate{
		Content: fmt.Sprintf("%s: %s", content, err.Error()),
		Flags:   discord.MessageFlagEphemeral,
	}
}
