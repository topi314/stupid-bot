package commands

import (
	"fmt"
	"strconv"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/json"
)

func (r *router) counterCommand(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	id, err := r.Database.CreateCounter(e.Ctx)
	if err != nil {
		return e.CreateMessage(createError("failed to create counter", err))
	}

	return e.CreateMessage(discord.MessageCreate{
		Components: []discord.ContainerComponent{
			discord.NewActionRow(
				discord.NewPrimaryButton("Click me!", fmt.Sprintf("/click-me/%d", id)),
			),
		},
	})
}

func (r *router) clickMeButton(d discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	counterID, err := strconv.Atoi(e.Vars["id"])
	if err != nil {
		return e.CreateMessage(createError("invalid counter ID", err))
	}

	count, err := r.Database.IncrementCounter(e.Ctx, counterID)
	if err != nil {
		return e.CreateMessage(createError("failed to increment counter", err))
	}

	if err = e.UpdateMessage(discord.MessageUpdate{
		Content: json.Ptr(fmt.Sprintf("You clicked me %d times!", count)),
	}); err != nil {
		return err
	}

	switch count {
	case 69:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Nice! %s", e.User().Mention()),
		})
	case 66, 420:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Blaze it! %s", e.User().Mention()),
		})
	case 418:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("I'm a teapot! %s", e.User().Mention()),
		})
	case 1337:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Leet! %s", e.User().Mention()),
		})
	case 2333:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Lavalink! %s", e.User().Mention()),
		})
	case 6969:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Nice! Nice! %s", e.User().Mention()),
		})
	case 42069:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Nice!\nBlaze it! %s", e.User().Mention()),
		})
	case 80085:
		_, err = e.CreateFollowupMessage(discord.MessageCreate{
			Content: fmt.Sprintf("Boobs! %s", e.User().Mention()),
		})
	}
	return err
}
