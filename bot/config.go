package bot

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/disgoorg/snowflake/v2"

	"github.com/topi314/stupid-bot/internal/ai"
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
		AI: ai.Config{
			Model:   ai.DefaultModel,
			Timeout: ai.DefaultTimeout,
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
	Log           log.Config          `toml:"log"`
	Bot           BotConfig           `toml:"bot"`
	Server        ServerConfig        `toml:"server"`
	OAuth         OAuthConfig         `toml:"oauth"`
	Storage       StorageConfig       `toml:"storage"`
	AI            ai.Config           `toml:"ai"`
	Notifications NotificationsConfig `toml:"notifications"`
	Preview       PreviewConfig       `toml:"preview"`
	Database      db.Config           `toml:"database"`
}

func (c Config) String() string {
	return fmt.Sprintf("\n Log: %s\n Bot: %s\n Server: %s\n OAuth: %s\n Storage: %s\n AI: %s\n Notifications: %s\n Preview: %s\n Database: %s\n",
		c.Log,
		c.Bot,
		c.Server,
		c.OAuth,
		c.Storage,
		c.AI,
		c.Notifications,
		c.Preview,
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

// OAuthConfig sets up logging in with Discord on the website. Only AllowedUsers get in, and logging in also reads the
// names of your servers. While ClientSecret or PublicURL is empty there is no login, and anyone who reaches the website
// can use it.
type OAuthConfig struct {
	// ClientSecret is the application's client secret from the Discord Developer Portal.
	ClientSecret string `toml:"client_secret"`
	// PublicURL is where the website is reachable, like https://stupid.topi.lol. <PublicURL>/api/discord/callback has to
	// be added as a redirect in the Developer Portal.
	PublicURL string `toml:"public_url"`
	// AllowedUsers are the Discord user IDs that may use the website.
	AllowedUsers []snowflake.ID `toml:"allowed_users"`
}

func (c OAuthConfig) Enabled() bool {
	return c.ClientSecret != "" && c.PublicURL != ""
}

func (c OAuthConfig) String() string {
	return fmt.Sprintf("\n   ClientSecret: %s\n   PublicURL: %s\n   AllowedUsers: %v",
		strings.Repeat("*", len(c.ClientSecret)),
		c.PublicURL,
		c.AllowedUsers,
	)
}

type StorageConfig struct {
	// Path is the folder the attachments of notes and issues are saved in.
	Path string `toml:"path"`
}

func (c StorageConfig) String() string {
	return fmt.Sprintf("\n   Path: %s", c.Path)
}
