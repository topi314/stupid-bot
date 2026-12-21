package bot

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/disgoorg/snowflake/v2"

	"github.com/topi314/stupid-bot/internal/db"
	"github.com/topi314/stupid-bot/internal/log"
)

func DefaultConfig() Config {
	return Config{
		Log: log.Config{
			Level:  slog.LevelInfo,
			Format: "text",
		},
		Bot: BotConfig{
			SyncCommands: true,
		},
		Server: ServerConfig{
			Address: ":8080",
		},
		Database: db.Config{
			Host:     "localhost",
			Port:     5432,
			Username: "stupid-bot",
			Password: "password",
			Database: "stupid-bot",
			SSLMode:  "disable",
		},
	}
}

type Config struct {
	Log      log.Config   `toml:"log"`
	Bot      BotConfig    `toml:"bot"`
	Server   ServerConfig `toml:"server"`
	Database db.Config    `toml:"database"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n Log: %s\n Bot: %s\n Server: %s\n Database: %s\n",
		c.Log,
		c.Bot,
		c.Server,
		c.Database,
	)
}

type BotConfig struct {
	Token        string         `toml:"token"`
	SyncCommands bool           `toml:"sync_commands"`
	GuildIDs     []snowflake.ID `toml:"guild_ids"`
}

func (c BotConfig) String() string {
	return fmt.Sprintf("\n   Token: %s\n   SyncCommands: %t\n   GuildIDs: %v",
		strings.Repeat("*", len(c.Token)),
		c.SyncCommands,
		c.GuildIDs,
	)
}

type ServerConfig struct {
	// Address is where the website and its API listen. They have no login of their own, put them behind a proxy which
	// handles that (like Authelia).
	Address string `toml:"address"`
}

func (c ServerConfig) String() string {
	return fmt.Sprintf("\n   Address: %s", c.Address)
}
