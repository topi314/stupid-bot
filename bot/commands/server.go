package commands

import (
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

func (c *commands) serverFeaturesCommand(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var features []string
	for _, feature := range e.PartialGuild().Features {
		features = append(features, fmt.Sprintf("- `%s`", feature))
	}

	return e.CreateMessage(discord.MessageCreate{
		Content: fmt.Sprintf("Server Features:\n%s", strings.Join(features, "\n")),
	})
}
