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
		Storage: StorageConfig{
			Path: "attachments",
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
	Log      log.Config    `toml:"log"`
	Bot      BotConfig     `toml:"bot"`
	Server   ServerConfig  `toml:"server"`
	OAuth    OAuthConfig   `toml:"oauth"`
	Storage  StorageConfig `toml:"storage"`
	Database db.Config     `toml:"database"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n Log: %s\n Bot: %s\n Server: %s\n OAuth: %s\n Storage: %s\n Database: %s\n",
		c.Log,
		c.Bot,
		c.Server,
		c.OAuth,
		c.Storage,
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

// OAuthConfig sets up logging in with Discord on the website, which reads the names of your servers. It is off while
// either is empty.
type OAuthConfig struct {
	// ClientSecret is the application's client secret from the Discord Developer Portal.
	ClientSecret string `toml:"client_secret"`
	// PublicURL is where the website is reachable, like https://stupid.topi.lol. <PublicURL>/api/discord/callback has to
	// be added as a redirect in the Developer Portal.
	PublicURL string `toml:"public_url"`
}

func (c OAuthConfig) Enabled() bool {
	return c.ClientSecret != "" && c.PublicURL != ""
}

func (c OAuthConfig) String() string {
	return fmt.Sprintf("\n   ClientSecret: %s\n   PublicURL: %s",
		strings.Repeat("*", len(c.ClientSecret)),
		c.PublicURL,
	)
}

type StorageConfig struct {
	// Path is the folder the attachments of notes and issues are saved in.
	Path string `toml:"path"`
}

func (c StorageConfig) String() string {
	return fmt.Sprintf("\n   Path: %s", c.Path)
}
