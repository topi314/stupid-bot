package commands

import (
	"fmt"
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

func (c *commands) serverFeaturesCommand(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	guild := e.PartialGuild()
	if guild == nil {
		return e.CreateMessage(createMsg("This only works in a server."))
	}

	features := make([]string, 0, len(guild.Features))
	for _, feature := range guild.Features {
		features = append(features, string(feature))
	}
	slices.Sort(features)

	body := "*None*"
	if len(features) > 0 {
		lines := make([]string, len(features))
		for i, feature := range features {
			lines[i] = "- `" + feature + "`"
		}
		body = cut(strings.Join(lines, "\n"), 3800)
	}
	return e.CreateMessage(v2Message(false, discord.NewContainer(
		discord.NewTextDisplay(fmt.Sprintf("## Server features\n-# %d %s", len(features), plural(len(features), "feature", "features"))),
		discord.NewSmallSeparator(),
		discord.NewTextDisplay(body),
	)))
}
