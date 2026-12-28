package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/handler/middleware"

	"github.com/topi314/stupid-bot/bot"
)

type commands struct {
	*bot.Bot
	// lists are the filters of the lists the bot sent, for paging through them.
	lists listStore
}

// New returns the router which handles all interactions.
func New(b *bot.Bot) handler.Router {
	c := &commands{Bot: b}

	r := handler.New()
	r.Use(middleware.Go)
	r.Use(c.rememberChannel)
	// r.Use(filterUsers)

	r.SlashCommand("/server-features", c.serverFeaturesCommand)
	r.SlashCommand("/helo", c.heloCommand)
	r.SlashCommand("/translate", c.translateCommand)
	r.MessageCommand("/translate", c.translateMessageCommand)
	r.SlashCommand("/counter", c.counterCommand)
	r.ButtonComponent("/click-me/{id}", c.clickMeButton)
	r.SlashCommand("/ping", c.pingCommand)
	r.SlashCommand("/note", c.noteCommand)
	r.Autocomplete("/note", c.noteAutocomplete)
	r.Route("/create-note", func(r handler.Router) {
		r.UserCommand("/", c.noteUserCommand)
		r.MessageCommand("/", c.noteMessageCommand)
	})
	r.Route("/notes", func(r handler.Router) {
		r.UserCommand("/", c.notesUserCommand)
		r.Route("/create", func(r handler.Router) {
			r.SlashCommand("/", c.noteCreateCommand)
			r.Modal("/user/{user_id}", c.noteCreateUserModal)
			r.Modal("/message/{message_id}", c.noteCreateMessageModal)
		})
		r.SlashCommand("/delete", c.noteDeleteCommand)
		r.Autocomplete("/delete", c.noteAutocomplete)
		r.SlashCommand("/list", c.noteListCommand)
		r.SlashCommand("/search", c.noteSearchCommand)
	})
	r.Route("/create-issue", func(r handler.Router) {
		r.MessageCommand("/", c.issueMessageCommand)
		r.Modal("/{channel_id}/{message_id}", c.issueCreateModal)
	})
	r.Route("/issue-reply/{issue_id}", func(r handler.Router) {
		r.ButtonComponent("/", c.issueReplyButton)
		r.Modal("/send", c.issueReplyModal)
	})
	r.Route("/issue-list/{list}", func(r handler.Router) {
		r.ButtonComponent("/page/{page}", c.issueListPageButton)
		r.SelectMenuComponent("/status", c.issueListStatusSelect)
	})
	r.SelectMenuComponent("/issue-show", c.issueShowSelect)
	r.ButtonComponent("/note-list/{list}/page/{page}", c.noteListPageButton)
	r.SelectMenuComponent("/note-send", c.noteSendSelect)
	r.ButtonComponent("/issue-status/{issue_id}/{status}", c.issueStatusButton)
	r.Route("/issue-ai/{issue_id}", func(r handler.Router) {
		r.ButtonComponent("/touch-up", c.issueTouchUpButton)
		r.ButtonComponent("/restore", c.issueRestoreButton)
	})
	r.Route("/add-to-issue", func(r handler.Router) {
		r.MessageCommand("/", c.addToIssueCommand)
		r.Modal("/{channel_id}/{message_id}", c.addToIssueModal)
	})
	r.Route("/issues", func(r handler.Router) {
		r.SlashCommand("/create", c.issueCreateCommand)
		r.Autocomplete("/create", c.tagAutocomplete)
		r.SlashCommand("/list", c.issueListCommand)
		r.Autocomplete("/list", c.tagAutocomplete)
		r.SlashCommand("/show", c.issueShowCommand)
		r.SlashCommand("/close", c.issueCloseCommand)
		r.SlashCommand("/reopen", c.issueReopenCommand)
		r.SlashCommand("/comment", c.issueCommentCommand)
		r.Autocomplete("/comment", c.issueAutocomplete)
		r.Autocomplete("/show", c.issueAutocomplete)
		r.Autocomplete("/close", c.issueAutocomplete)
		r.Autocomplete("/reopen", c.issueAutocomplete)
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
	return updateMsg(fmt.Sprintf("%s: %s", content, err.Error()))
}
