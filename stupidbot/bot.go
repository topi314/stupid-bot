package stupidbot

import (
	"context"
	"time"

	"github.com/disgoorg/disgo/bot"
)

func New(cfg Config, client bot.Client, database *Database, translator *Translator) *Bot {
	return &Bot{
		Cfg:        cfg,
		Client:     client,
		Database:   database,
		Translator: translator,
	}
}

type Bot struct {
	Cfg        Config
	Client     bot.Client
	Database   *Database
	Translator *Translator
}

func (b *Bot) Start() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.Client.OpenGateway(ctx); err != nil {
		return err
	}

	return nil
}

func (b *Bot) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b.Client.Close(ctx)
}
