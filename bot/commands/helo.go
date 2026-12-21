package commands

import (
	"bytes"
	_ "embed"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

// heloGif is uploaded with every /helo, since Discord expires links to old attachments.
//
//go:embed helo.gif
var heloGif []byte

func (c *commands) heloCommand(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	// Uploading the gif can take longer than the 3 seconds Discord waits for an answer.
	if err := e.DeferCreateMessage(false); err != nil {
		return err
	}

	// Embeds with the same URL show up together as one gallery.
	embeds := make([]discord.Embed, 0, 5)
	for range 5 {
		embeds = append(embeds, discord.Embed{
			URL: "https://github.com/topi314/stupid-bot",
			Image: &discord.EmbedResource{
				URL: "attachment://helo.gif",
			},
		})
	}

	_, err := e.UpdateInteractionResponse(discord.MessageUpdate{
		Embeds: &embeds,
		Files: []*discord.File{
			{
				Name:   "helo.gif",
				Reader: bytes.NewReader(heloGif),
			},
		},
	})
	return err
}
