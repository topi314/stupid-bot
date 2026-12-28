package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSuggest(t *testing.T) {
	var got chatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{"role": "assistant", "content": `{"title": " Counter double-counts on fast clicks ", "projects": ["bot", "Bot", " website "]}`},
			"done":    true,
		})
	}))
	defer server.Close()

	client := New(Config{URL: server.URL + "/"})
	suggestion, err := client.Suggest(context.Background(), Request{Title: "counter bug", Description: "clicking fast counts twice", Existing: []string{"bot", "website"}})
	if err != nil {
		t.Fatal(err)
	}
	want := Suggestion{Title: "Counter double-counts on fast clicks", Projects: []string{"bot", "website"}, Labels: []string{}}
	if !reflect.DeepEqual(suggestion, want) {
		t.Fatalf("got %+v, want %+v", suggestion, want)
	}

	if got.Model != DefaultModel || got.Stream || got.Think || got.Format == nil {
		t.Fatalf("unexpected request: %+v", got)
	}
	if len(got.Messages) != 2 || !strings.Contains(got.Messages[1].Content, "Existing projects: bot, website") || !strings.Contains(got.Messages[1].Content, "clicking fast counts twice") {
		t.Fatalf("unexpected messages: %+v", got.Messages)
	}
}

func TestSuggestError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error": "model \"qwen3.5:9b\" not found, try pulling it first"}`))
	}))
	defer server.Close()

	_, err := New(Config{URL: server.URL}).Suggest(context.Background(), Request{Title: "a"})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v", err)
	}
}
