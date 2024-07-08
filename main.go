package main

import (
	_ "embed"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/handler"
	"github.com/mattn/go-colorable"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/commands"
	"github.com/topi314/stupid-bot/stupidbot"
)

//go:embed sql/schema.sql
var schema string

func main() {
	cfg, err := stupidbot.LoadConfig("config.json")
	if err != nil {
		slog.Error("failed to load config", tint.Err(err))
		os.Exit(-1)
	}

	setupLogger(cfg.Log)

	client, err := disgo.New(cfg.Token, bot.WithDefaultGateway())
	if err != nil {
		slog.Error("failed to create disgo client", tint.Err(err))
		os.Exit(-1)
	}

	db, err := stupidbot.NewDatabase(cfg.Database, schema)
	if err != nil {
		slog.Error("failed to create database", tint.Err(err))
		os.Exit(-1)
	}

	translator := stupidbot.NewTranslator()

	b := stupidbot.New(cfg, client, db, translator)
	client.AddEventListeners(commands.Router(b))

	if err = handler.SyncCommands(client, commands.Commands, nil); err != nil {
		slog.Error("failed to sync commands", tint.Err(err))
	}

	if err = b.Start(); err != nil {
		slog.Error("failed to start bot", tint.Err(err))
		os.Exit(-1)
	}
	defer b.Stop()

	slog.Info("press CTRL+C to exit")
	s := make(chan os.Signal, 1)
	signal.Notify(s, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-s
}

const (
	ansiFaint         = "\033[2m"
	ansiWhiteBold     = "\033[37;1m"
	ansiYellowBold    = "\033[33;1m"
	ansiCyanBold      = "\033[36;1m"
	ansiCyanBoldFaint = "\033[36;1;2m"
	ansiRedFaint      = "\033[31;2m"
	ansiRedBold       = "\033[31;1m"

	ansiRed     = "\033[31m"
	ansiYellow  = "\033[33m"
	ansiGreen   = "\033[32m"
	ansiMagenta = "\033[35m"
)

func setupLogger(cfg stupidbot.LogConfig) {
	var h slog.Handler
	switch cfg.Format {
	case "json":
		h = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
			AddSource: cfg.AddSource,
			Level:     cfg.Level,
		})

	case "text":
		h = tint.NewHandler(colorable.NewColorable(os.Stdout), &tint.Options{
			AddSource: cfg.AddSource,
			Level:     cfg.Level,
			NoColor:   cfg.NoColor,
			LevelColors: map[slog.Level]string{
				slog.LevelDebug: ansiMagenta,
				slog.LevelInfo:  ansiGreen,
				slog.LevelWarn:  ansiYellow,
				slog.LevelError: ansiRed,
			},
			Colors: map[tint.Kind]string{
				tint.KindTime:            ansiYellowBold,
				tint.KindSourceFile:      ansiCyanBold,
				tint.KindSourceSeparator: ansiCyanBoldFaint,
				tint.KindSourceLine:      ansiCyanBold,
				tint.KindMessage:         ansiWhiteBold,
				tint.KindKey:             ansiFaint,
				tint.KindSeparator:       ansiFaint,
				tint.KindValue:           ansiWhiteBold,
				tint.KindErrorKey:        ansiRedFaint,
				tint.KindErrorSeparator:  ansiFaint,
				tint.KindErrorValue:      ansiRedBold,
			},
		})
	default:
		slog.Error("Unknown log format", slog.String("format", cfg.Format))
		os.Exit(-1)
	}
	slog.SetDefault(slog.New(h))
}
