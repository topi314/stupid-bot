package commands

import (
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

func (r *router) translateCommand(d discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	text := d.String("text")
	from, ok := d.OptString("from")
	if !ok {
		from = "auto"
	}
	to, ok := d.OptString("to")
	if !ok {
		to = "en"
	}

	if err := e.DeferCreateMessage(true); err != nil {
		return err
	}

	translated, sourceLanguage, err := r.Translator.Translate(e.Ctx, text, from, to)
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("Failed to translate", err))
		return err
	}

	_, err = e.UpdateInteractionResponse(updateMsg(fmt.Sprintf("Translated: %s\nFrom: %s", translated, sourceLanguage)))
	return err
}

func (r *router) translateMessageCommand(d discord.MessageCommandInteractionData, e *handler.CommandEvent) error {
	if err := e.DeferCreateMessage(true); err != nil {
		return err
	}

	translated, sourceLanguage, err := r.Translator.Translate(e.Ctx, d.TargetMessage().Content, "auto", "en")
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("Failed to translate", err))
		return err
	}

	_, err = e.UpdateInteractionResponse(updateMsg(fmt.Sprintf("Translated: %s\nFrom: %s", translated, sourceLanguage)))
	return err
}
