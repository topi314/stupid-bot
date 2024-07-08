package stupidbot

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

type Note struct {
	ID        int64        `db:"id"`
	Name      string       `db:"name"`
	Content   string       `db:"content"`
	GuildID   snowflake.ID `db:"guild_id"`
	ChannelID snowflake.ID `db:"channel_id"`
	UserID    snowflake.ID `db:"user_id"`
	CreatedAt time.Time    `db:"created_at"`
}

type NotesFilter struct {
	Name      *string       `db:"name"`
	Content   *string       `db:"content"`
	GuildID   *snowflake.ID `db:"guild_id"`
	ChannelID *snowflake.ID `db:"channel_id"`
	UserID    *snowflake.ID `db:"user_id"`
}

func NewDatabase(cfg DatabaseConfig, schema string) (*Database, error) {
	pgCfg, err := pgx.ParseConfig(cfg.PostgresDataSourceName())
	if err != nil {
		return nil, err
	}

	db, err := sqlx.Open("pgx", stdlib.RegisterConnConfig(pgCfg))
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	if _, err = db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("failed to execute schema: %w", err)
	}

	return &Database{
		db: db,
	}, nil
}

type Database struct {
	db *sqlx.DB
}

func (d *Database) Close() error {
	return d.db.Close()
}

func (d *Database) CreateNote(ctx context.Context, note Note) error {
	if _, err := d.db.NamedExecContext(ctx, "INSERT INTO notes (name, content, guild_id, channel_id, user_id) VALUES (:name, :content, :guild_id, :channel_id, :user_id)", note); err != nil {
		return fmt.Errorf("failed to create note: %w", err)
	}

	return nil
}

func (d *Database) GetNoteByName(ctx context.Context, name string) (*Note, error) {
	var note Note
	if err := d.db.GetContext(ctx, &note, "SELECT * FROM notes WHERE name = $1", name); err != nil {
		return nil, fmt.Errorf("failed to get note by name: %w", err)
	}
	return &note, nil
}

func (d *Database) GetNotes(ctx context.Context, guildID *snowflake.ID, channelID *snowflake.ID, userID *snowflake.ID) ([]Note, error) {
	query := "SELECT * FROM notes WHERE true"
	arg := NotesFilter{
		GuildID:   guildID,
		ChannelID: channelID,
		UserID:    userID,
	}

	if guildID != nil {
		query += " AND guild_id = :guild_id"
	}
	if channelID != nil {
		query += " AND channel_id = :channel_id"
	}
	if userID != nil {
		query += " AND user_id = :user_id"
	}

	query, args, err := d.db.BindNamed(query, arg)
	if err != nil {
		return nil, fmt.Errorf("failed to bind named: %w", err)
	}

	var notes []Note
	if err = d.db.SelectContext(ctx, &notes, query, args...); err != nil {
		return nil, fmt.Errorf("failed to get notes: %w", err)
	}
	return notes, nil
}

func (d *Database) SearchNotes(ctx context.Context, name *string, content *string, guildID *snowflake.ID, channelID *snowflake.ID, userID *snowflake.ID) ([]Note, error) {
	if name == nil && content == nil && guildID == nil && channelID == nil && userID == nil {
		return nil, errors.New("at least one of name, content, guildID, channelID, or userID must be provided")
	}
	query := "SELECT * FROM notes WHERE true"
	arg := NotesFilter{
		Name:      name,
		Content:   content,
		GuildID:   guildID,
		ChannelID: channelID,
		UserID:    userID,
	}

	if name != nil {
		query += " AND name = :name"
	}
	if content != nil {
		query += " AND content = :content"
	}
	if guildID != nil {
		query += " AND guild_id = :guild_id"
	}
	if channelID != nil {
		query += " AND channel_id = :channel_id"
	}
	if userID != nil {
		query += " AND user_id = :user_id"
	}

	query, args, err := d.db.BindNamed(query, arg)
	if err != nil {
		return nil, fmt.Errorf("failed to bind named: %w", err)
	}

	var notes []Note
	if err := d.db.SelectContext(ctx, &notes, query, args...); err != nil {
		return nil, fmt.Errorf("failed to search notes: %w", err)
	}
	return notes, nil
}

func (d *Database) DeleteNoteByName(ctx context.Context, name string) error {
	if _, err := d.db.ExecContext(ctx, "DELETE FROM notes WHERE name = $1", name); err != nil {
		return fmt.Errorf("failed to delete note by name: %w", err)
	}
	return nil
}

func (d *Database) CreateCounter(ctx context.Context) (int, error) {
	var id int
	if err := d.db.GetContext(ctx, &id, "INSERT INTO counters DEFAULT VALUES RETURNING id"); err != nil {
		return 0, fmt.Errorf("failed to create counter: %w", err)
	}
	return id, nil
}

func (d *Database) IncrementCounter(ctx context.Context, id int) (int, error) {
	var count int
	if err := d.db.GetContext(ctx, &count, "UPDATE counters SET count = count + 1 WHERE id = $1 RETURNING count", id); err != nil {
		return 0, fmt.Errorf("failed to increment counter: %w", err)
	}
	return count, nil
}
