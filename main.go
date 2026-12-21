package main

import (
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/config"
	"github.com/topi314/stupid-bot/internal/log"
	"github.com/topi314/stupid-bot/internal/version"
	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/bot/commands"
)

func main() {
	cfgPath := flag.String("config", "config.toml", "path to config file")
	flag.Parse()

	slog.Info("stupid-bot is starting...", slog.String("config", *cfgPath), slog.String("version", version.Version), slog.String("commit", version.Commit), slog.String("go_version", version.GoVersion))

	cfg := bot.DefaultConfig()
	if err := config.Load(*cfgPath, &cfg); err != nil {
		slog.Error("failed to load config", tint.Err(err))
		return
	}

	log.Setup(cfg.Log)
	slog.Info("Config loaded", slog.String("config", cfg.String()))

	b, err := bot.New(cfg, version.Version, version.Commit)
	if err != nil {
		slog.Error("failed to create bot", tint.Err(err))
		return
	}
	defer b.Close()

	b.Discord.AddEventListeners(commands.New(b))

	if err = b.Start(commands.Commands); err != nil {
		slog.Error("failed to start bot", tint.Err(err))
		return
	}

	slog.Info("stupid-bot is running. Press CTRL-C to exit.")
	s := make(chan os.Signal, 1)
	signal.Notify(s, syscall.SIGINT, syscall.SIGTERM)
	<-s
	slog.Info("Shutting down...")
}
