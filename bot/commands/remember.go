package commands

import (
	"context"
	"log/slog"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// rememberChannel saves the name of the channel every interaction comes from. A user-installed bot can't look channels
// up later, but Discord sends the channel with each interaction, and the website shows its name instead of its ID.
func (c *commands) rememberChannel(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		if params, ok := channelParams(e.Channel()); ok {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := c.Database.UpsertChannel(ctx, params); err != nil {
					slog.Warn("failed to remember channel", slog.Any("channel_id", params.ID), tint.Err(err))
				}
			}()
		}
		return next(e)
	}
}

func channelParams(channel discord.InteractionChannel) (dbsqlc.UpsertChannelParams, bool) {
	switch ch := channel.MessageChannel.(type) {
	case nil:
		return dbsqlc.UpsertChannelParams{}, false
	case discord.DMChannel:
		// A DM is named after who it is with, which Discord leaves out at times.
		if len(ch.Recipients) == 0 {
			return dbsqlc.UpsertChannelParams{}, false
		}
		return dbsqlc.UpsertChannelParams{ID: int64(ch.ID()), Name: ch.Recipients[0].EffectiveName()}, true
	case discord.GuildChannel:
		if ch.Name() == "" {
			return dbsqlc.UpsertChannelParams{}, false
		}
		return dbsqlc.UpsertChannelParams{ID: int64(ch.ID()), GuildID: int64(ch.GuildID()), Name: ch.Name()}, true
	default:
		if ch.Name() == "" {
			return dbsqlc.UpsertChannelParams{}, false
		}
		return dbsqlc.UpsertChannelParams{ID: int64(ch.ID()), Name: ch.Name()}, true
	}
}
