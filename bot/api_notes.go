package bot

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

type notesResponse struct {
	Notes []noteResponse `json:"notes"`
	Names names          `json:"names"`
}

type noteResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Content   string    `json:"content"`
	GuildID   Snowflake `json:"guild_id"`
	ChannelID Snowflake `json:"channel_id"`
	UserID    Snowflake `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

func newNoteResponse(note dbsqlc.Note) noteResponse {
	return noteResponse{
		ID:        note.ID,
		Name:      note.Name,
		Content:   note.Content,
		GuildID:   Snowflake(note.GuildID),
		ChannelID: Snowflake(note.ChannelID),
		UserID:    Snowflake(note.UserID),
		CreatedAt: note.CreatedAt.Time,
	}
}

func (b *Bot) handleNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := b.Database.ListNotes(r.Context(), dbsqlc.ListNotesParams{})
	if err != nil {
		b.internalError(w, r, "failed to list notes", err)
		return
	}

	response := make([]noteResponse, 0, len(notes))
	var request nameRequest
	for _, note := range notes {
		response = append(response, newNoteResponse(note))
		request.user(note.UserID)
		request.channel(note.ChannelID)
		request.guild(note.GuildID)
		request.mentions(note.Content)
	}
	writeJSON(w, http.StatusOK, notesResponse{
		Notes: response,
		Names: b.resolveNames(r.Context(), request),
	})
}

type noteRequest struct {
	Name      string    `json:"name"`
	Content   string    `json:"content"`
	GuildID   Snowflake `json:"guild_id"`
	ChannelID Snowflake `json:"channel_id"`
	UserID    Snowflake `json:"user_id"`
}

// validate trims the note and returns a message for the user when something is wrong with it.
func (n *noteRequest) validate() string {
	n.Name = strings.TrimSpace(n.Name)
	if n.Name == "" {
		return "A note needs a name"
	}
	if len(n.Name) > 255 {
		return "The name can be at most 255 characters long"
	}
	if strings.TrimSpace(n.Content) == "" {
		return "A note needs some content"
	}
	return ""
}

func (b *Bot) handleCreateNote(w http.ResponseWriter, r *http.Request) {
	var request noteRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if msg := request.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	note, err := b.Database.CreateNote(r.Context(), dbsqlc.CreateNoteParams{
		Name:      request.Name,
		Content:   request.Content,
		GuildID:   int64(request.GuildID),
		ChannelID: int64(request.ChannelID),
		UserID:    int64(request.UserID),
	})
	if err != nil {
		b.noteError(w, r, "failed to create note", err)
		return
	}
	writeJSON(w, http.StatusCreated, newNoteResponse(note))
}

func (b *Bot) handleUpdateNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "note")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid note ID")
		return
	}
	var request noteRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if msg := request.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	note, err := b.Database.UpdateNote(r.Context(), dbsqlc.UpdateNoteParams{
		ID:      id,
		Name:    request.Name,
		Content: request.Content,
	})
	if err != nil {
		b.noteError(w, r, "failed to update note", err)
		return
	}
	writeJSON(w, http.StatusOK, newNoteResponse(note))
}

func (b *Bot) handleDeleteNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "note")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid note ID")
		return
	}

	deleted, err := b.Database.DeleteNote(r.Context(), id)
	if err != nil {
		b.internalError(w, r, "failed to delete note", err)
		return
	}
	if deleted == 0 {
		writeError(w, http.StatusNotFound, "That note doesn't exist anymore")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// noteError answers with what went wrong with a note the user can fix, or an internal error.
func (b *Bot) noteError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "That note doesn't exist anymore")
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		writeError(w, http.StatusConflict, "A note with that name already exists")
		return
	}
	b.internalError(w, r, msg, err)
}
