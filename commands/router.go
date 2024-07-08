package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/handler/middleware"
	"github.com/disgoorg/json"

	"github.com/topi314/stupid-bot/stupidbot"
)

type router struct {
	*stupidbot.Bot
}

func Router(bot *stupidbot.Bot) handler.Router {
	ro := &router{Bot: bot}

	r := handler.New()
	r.Use(middleware.Go)

	r.SlashCommand("/helo", ro.heloCommand)
	r.SlashCommand("/translate", ro.translateCommand)
	r.MessageCommand("/translate", ro.translateMessageCommand)
	r.SlashCommand("/counter", ro.counterCommand)
	r.ButtonComponent("/click-me/{id}", ro.clickMeButton)
	r.SlashCommand("/ping", ro.pingCommand)
	r.SlashCommand("/note", ro.noteCommand)
	r.Route("/create-note", func(r handler.Router) {
		r.UserCommand("/", ro.noteUserCommand)
		r.MessageCommand("/", ro.noteMessageCommand)
	})
	r.Route("/notes", func(r handler.Router) {
		r.UserCommand("/", ro.notesUserCommand)
		r.Route("/create", func(r handler.Router) {
			r.SlashCommand("/", ro.noteCreateCommand)
			r.Modal("/user/{user_id}", ro.noteCreateUserModal)
			r.Modal("/message", ro.noteCreateMessageModal)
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

func updateMsg(content string) discord.MessageUpdate {
	return discord.MessageUpdate{
		Content: &content,
	}
}

func updateError(content string, err error) discord.MessageUpdate {
	return discord.MessageUpdate{
		Content: json.Ptr(fmt.Sprintf("%s: %s", content, err.Error())),
	}
}
