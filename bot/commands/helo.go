package commands

import (
	_ "embed"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

func (c *commands) heloCommand(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	var embeds []discord.Embed
	for range 5 {
		embeds = append(embeds, discord.Embed{
			URL: "https://cdn.discordapp.com/attachments/730879265956167743/1259654925311414343/helo.gif",
			Image: &discord.EmbedResource{
				URL: "https://cdn.discordapp.com/attachments/730879265956167743/1259654925311414343/helo.gif",
			},
		})
	}
	return e.CreateMessage(discord.MessageCreate{
		Embeds: embeds,
	})
}
