package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

func filterUsers(next handler.Handler) handler.Handler {
	return func(e *handler.InteractionEvent) error {
		if member := e.Member(); member != nil {
			if member.Permissions.Missing(discord.PermissionUseExternalApps) {
				return nil
			}
		}

		return next(e)
	}
}
