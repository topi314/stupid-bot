package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"

	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/internal/db"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// checkV2 checks a components v2 message against Discord's limits, which it would refuse otherwise.
func checkV2(t *testing.T, name string, components []discord.LayoutComponent) {
	t.Helper()
	data, err := json.Marshal(components)
	if err != nil {
		t.Fatal(err)
	}
	var tree []any
	if err = json.Unmarshal(data, &tree); err != nil {
		t.Fatal(err)
	}

	var count, text int
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			if _, ok := v["type"]; ok {
				count++
			}
			if content, ok := v["content"].(string); ok {
				text += len([]rune(content))
			}
			if id, ok := v["custom_id"].(string); ok && len(id) > 100 {
				t.Errorf("%s: custom ID %q is longer than 100 characters", name, id)
			}
			if label, ok := v["label"].(string); ok && v["type"] == float64(discord.ComponentTypeButton) && len([]rune(label)) > 80 {
				t.Errorf("%s: button label %q is longer than 80 characters", name, label)
			}
			if options, ok := v["options"].([]any); ok {
				if len(options) > 25 {
					t.Errorf("%s: a dropdown has %d options, at most 25 work", name, len(options))
				}
				for _, o := range options {
					option := o.(map[string]any)
					for _, field := range []string{"label", "value", "description"} {
						if s, ok := option[field].(string); ok && len([]rune(s)) > 100 {
							t.Errorf("%s: dropdown option %s %q is longer than 100 characters", name, field, s)
						}
					}
				}
			}
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(tree)
	if count > 40 {
		t.Errorf("%s: %d components, at most 40 work", name, count)
	}
	if text > 4000 {
		t.Errorf("%s: %d characters of text, at most 4000 work", name, text)
	}
	t.Logf("%s: %d components, %d characters", name, count, text)
}

// TestRender renders the bot's messages with long titles and many issues and notes, against the database on
// localhost:STUPID_BOT_TEST_DB_PORT, and checks them against Discord's limits.
func TestRender(t *testing.T) {
	port, _ := strconv.Atoi(os.Getenv("STUPID_BOT_TEST_DB_PORT"))
	if port == 0 {
		t.Skip("STUPID_BOT_TEST_DB_PORT isn't set")
	}
	cfg := bot.DefaultConfig()
	cfg.Database.Port = port
	cfg.OAuth.PublicURL = "https://stupid.example"
	database, err := db.New(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	c := &commands{Bot: &bot.Bot{Config: cfg, Database: database}}
	ctx := context.Background()

	long := strings.Repeat("Very long title words ", 9)
	link := "https://discord.com/channels/123456789012345678/123456789012345678/123456789012345678"
	var issue dbsqlc.Issue
	for i := range 25 {
		issue, err = database.CreateIssue(ctx, dbsqlc.CreateIssueParams{
			Title:       fmt.Sprintf("%d %s", i, long)[:200],
			Description: strings.Repeat("A long description with **markdown**. ", 120)[:4000],
			CreatedBy:   170939974227591168,
			Projects:    []string{"a-really-long-project-name-that-is-fifty-chars-ok", "website", "bot"},
			Labels:      []string{"bug", "a-really-long-label-name-that-is-fifty-chars-okay"},
			SourceURL:   &link,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	original := "the original"
	issue.OriginalDescription = &original

	checkV2(t, "issue card", c.issueMessage(ctx, issue, "✅ Issue created!\n-# ✨ The AI named it, picked its projects and labels and touched up the description (the original is kept on the website)."))

	state := &issueListState{Status: "all"}
	key := c.lists.put(state)
	for _, page := range []int{0, 1, 2, 99} {
		components, err := c.issueListPage(ctx, key, state, page)
		if err != nil {
			t.Fatal(err)
		}
		checkV2(t, fmt.Sprintf("issue list page %d", page), components)
	}
	empty := &issueListState{Status: "active", Label: "nothing-has-this"}
	components, err := c.issueListPage(ctx, c.lists.put(empty), empty, 0)
	if err != nil {
		t.Fatal(err)
	}
	checkV2(t, "empty issue list", components)

	for i := range 23 {
		if _, err = database.CreateNote(ctx, dbsqlc.CreateNoteParams{Name: fmt.Sprintf("note-%d-%s", i, strings.Repeat("x", 80)), Content: strings.Repeat("Note text\nwith lines. ", 200)}); err != nil {
			t.Fatal(err)
		}
	}
	notes := &noteListState{Filters: "in <#123456789012345678> · for <@170939974227591168>", Load: func(ctx context.Context) ([]dbsqlc.Note, error) {
		return database.ListNotes(ctx, dbsqlc.ListNotesParams{})
	}}
	components, err = c.noteListPage(ctx, c.lists.put(notes), notes, 2)
	if err != nil {
		t.Fatal(err)
	}
	checkV2(t, "note list", components)

	if _, ok := c.lists.get("unknown"); ok {
		t.Error("an unknown list was found")
	}
}
