package ai

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLive asks a real Ollama server, set with STUPID_BOT_OLLAMA_URL (and STUPID_BOT_OLLAMA_MODEL), for suggestions.
func TestLive(t *testing.T) {
	url := os.Getenv("STUPID_BOT_OLLAMA_URL")
	if url == "" {
		t.Skip("STUPID_BOT_OLLAMA_URL isn't set")
	}
	client := New(Config{URL: url, Model: os.Getenv("STUPID_BOT_OLLAMA_MODEL")})
	existing := []string{"bot", "website", "mcp"}
	for _, issue := range []struct{ title, description string }{
		{"counter bug", "when i click the counter button really fast it sometimes counts twice"},
		{"", "the issues page on the website jumps around when the scrollbar shows up, also dark mode looks off on the share page"},
		{"Claude can't log in", "Adding the MCP connector in claude.ai fails after the Discord login with invalid_grant"},
		{"Übersetzung", "/translate übersetzt Nachrichten mit Emojis falsch, die Emojis verschwinden"},
	} {
		start := time.Now()
		suggestion, err := client.Suggest(context.Background(), Request{Title: issue.title, Description: issue.description, Existing: existing, ExistingLabels: []string{"bug", "feature"}, TouchUp: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%5.1fs %q -> %q projects %q labels %q", time.Since(start).Seconds(), issue.title, suggestion.Title, suggestion.Projects, suggestion.Labels)
	}
}
