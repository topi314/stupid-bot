package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/oauth2"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/ai"
	"github.com/topi314/stupid-bot/internal/db"
	"github.com/topi314/stupid-bot/internal/translate"
)

// Bot is stupid-bot: the Discord bot and the website with its API.
type Bot struct {
	Config     Config
	Version    string
	Commit     string
	Started    time.Time
	Discord    *bot.Client
	Database   *db.DB
	Translator *translate.Translator
	// AI suggests titles and projects for issues, nil when ai.url isn't set.
	AI       *ai.Client
	Commands []discord.ApplicationCommandCreate
	server   *http.Server
	names    *nameCache
	// attachments downloads and keeps the files of the messages notes and issues are made from.
	attachments *attachmentStore
	// oauth logs in with Discord to read the names of your servers, nil when it isn't set up.
	oauth *oauth2.Client
	// dms are the DM channels notifications are sent in.
	dms dmChannels
	// commentWaits wakes up the agents waiting for comments with wait_for_issue_comment.
	commentWaits commentWaiters
	// mcpCodes are the OAuth authorization codes MCP clients trade for tokens.
	mcpCodes *mcpCodes
	ctx      context.Context
	cancel   context.CancelFunc
}

func New(cfg Config, version string, commit string) (*Bot, error) {
	if cfg.Bot.Token == "" {
		return nil, errors.New("bot.token is required")
	}

	if err := os.MkdirAll(cfg.Storage.Path, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create storage folder: %w", err)
	}

	database, err := db.New(cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	client, err := disgo.New(cfg.Bot.Token,
		bot.WithGatewayConfigOpts(
			gateway.WithIntents(gateway.IntentsNone),
		),
	)
	if err != nil {
		database.Close()
		return nil, fmt.Errorf("failed to create discord client: %w", err)
	}

	var oauth *oauth2.Client
	if cfg.OAuth.Enabled() {
		oauth = oauth2.New(client.ApplicationID, cfg.OAuth.ClientSecret)
		if len(cfg.OAuth.AllowedUsers) == 0 {
			slog.Warn("oauth.allowed_users is empty, so nobody can log in to the website")
		}
	} else {
		slog.Warn("oauth isn't set up, so the website has no login and anyone who reaches it can use it")
	}

	return &Bot{
		oauth:       oauth,
		mcpCodes:    newMCPCodes(),
		Config:      cfg,
		Version:     version,
		Commit:      commit,
		Started:     time.Now(),
		Discord:     client,
		Database:    database,
		Translator:  translate.New(),
		AI:          ai.New(cfg.AI),
		names:       newNameCache(),
		attachments: newAttachmentStore(),
	}, nil
}

// Start syncs the commands when configured, connects to the gateway and starts the website.
func (b *Bot) Start(commands []discord.ApplicationCommandCreate) error {
	b.Commands = commands
	b.ctx, b.cancel = context.WithCancel(context.Background())
	if b.authEnabled() {
		go b.cleanMCPTokens(b.ctx)
	}

	routes, err := b.routes()
	if err != nil {
		return err
	}
	b.server = &http.Server{
		Addr:              b.Config.Server.Address,
		Handler:           routes,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		slog.Info("Website listening", slog.String("address", b.Config.Server.Address))
		if err := b.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("website failed", tint.Err(err))
		}
	}()

	if b.Config.Bot.SyncCommands {
		go func() {
			slog.Info("Syncing commands", slog.Any("guild_ids", b.Config.Bot.GuildIDs))
			if err := handler.SyncCommands(b.Discord, commands, b.Config.Bot.GuildIDs); err != nil {
				slog.Error("failed to sync commands", tint.Err(err))
			}
		}()
	}

	go func() {
		if err := b.Discord.OpenGateway(context.Background()); err != nil {
			slog.Error("failed to open gateway", tint.Err(err))
		}
	}()
	return nil
}

// Connected reports whether the gateway is connected and ready.
func (b *Bot) Connected() bool {
	return b.Discord.Gateway != nil && b.Discord.Gateway.Status() == gateway.StatusReady
}

func (b *Bot) Close() {
	if b.cancel != nil {
		b.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if b.server != nil {
		if err := b.server.Shutdown(ctx); err != nil {
			slog.Error("failed to shut down website", tint.Err(err))
		}
	}
	b.Discord.Close(ctx)
	b.Database.Close()
}
