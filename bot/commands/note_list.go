package commands

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

const notesPerPage = 10

// noteListState is what a notes list shows, kept in the listStore while its message can be paged through.
type noteListState struct {
	// Filters say which notes these are, like "in #general".
	Filters string
	Load    func(ctx context.Context) ([]dbsqlc.Note, error)
}

// noteList answers with the first page of notes, only to whoever asked.
func (c *commands) noteList(e *handler.CommandEvent, filters string, load func(ctx context.Context) ([]dbsqlc.Note, error)) error {
	state := &noteListState{Filters: filters, Load: load}
	key := c.lists.put(state)
	components, err := c.noteListPage(e.Ctx, key, state, 0)
	if err != nil {
		return e.CreateMessage(createError("failed to get notes", err))
	}
	return e.CreateMessage(v2Message(true, components...))
}

// noteListPage shows a page of notes, with a dropdown to send one and ◀ ▶ to page.
func (c *commands) noteListPage(ctx context.Context, key string, state *noteListState, page int) ([]discord.LayoutComponent, error) {
	notes, err := state.Load(ctx)
	if err != nil {
		return nil, err
	}
	page, pages, start, end := pageOf(page, len(notes), notesPerPage)

	subtitle := fmt.Sprintf("%d %s", len(notes), plural(len(notes), "note", "notes"))
	if state.Filters != "" {
		subtitle = state.Filters + " · " + subtitle
	}

	var body strings.Builder
	for _, note := range notes[start:end] {
		fmt.Fprintf(&body, "**%s**\n-# %s\n", cut(note.Name, 100), notePreview(note.Content))
	}
	if len(notes) == 0 {
		body.WriteString("*No notes found.*")
	}

	container := []discord.ContainerSubComponent{
		discord.NewTextDisplay("## Notes\n-# " + subtitle),
		discord.NewSmallSeparator(),
		discord.NewTextDisplay(strings.TrimSpace(body.String())),
	}
	if len(notes) > 0 {
		options := make([]discord.StringSelectMenuOption, 0, end-start)
		for _, note := range notes[start:end] {
			option := discord.NewStringSelectMenuOption(cut(note.Name, 100), strconv.FormatInt(note.ID, 10))
			if preview := notePreview(note.Content); preview != "" {
				option = option.WithDescription(cut(preview, 100))
			}
			options = append(options, option)
		}
		container = append(container,
			discord.NewSmallSeparator(),
			discord.NewActionRow(discord.NewStringSelectMenu("/note-send", "Send a note…", options...)),
		)
	}
	if pages > 1 {
		container = append(container, pageButtons(fmt.Sprintf("/note-list/%s/page", key), page, pages))
	}
	return []discord.LayoutComponent{discord.NewContainer(container...)}, nil
}

// notePreview is a note's text on one short line.
func notePreview(content string) string {
	return cut(strings.Join(strings.Fields(content), " "), 120)
}

func (c *commands) noteListPageButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	state, ok := c.lists.get(e.Vars["list"])
	if !ok {
		return e.CreateMessage(createMsg(listTooOld))
	}
	page, _ := strconv.Atoi(e.Vars["page"])
	components, err := c.noteListPage(e.Ctx, e.Vars["list"], state.(*noteListState), page)
	if err != nil {
		return e.CreateMessage(createError("failed to get notes", err))
	}
	return e.UpdateMessage(v2Update(components...))
}

// noteSendSelect sends the picked note, like /note does.
func (c *commands) noteSendSelect(data discord.SelectMenuInteractionData, e *handler.ComponentEvent) error {
	values := data.(discord.StringSelectMenuInteractionData).Values
	if len(values) == 0 {
		return e.DeferUpdateMessage()
	}
	id, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil {
		return e.CreateMessage(createError("invalid note ID", err))
	}
	note, err := c.Database.GetNote(e.Ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return e.CreateMessage(createMsg("That note doesn't exist anymore."))
	}
	if err != nil {
		return e.CreateMessage(createError("failed to get note", err))
	}
	// The list is private, so is the note it sends. /note sends it for everyone to see.
	return c.sendNote(e.Ctx, e, note, true)
}
