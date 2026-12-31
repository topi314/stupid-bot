package bot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/topi314/stupid-bot/internal/db"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// TestMCPIssueWork runs what an agent working on an issue does through the MCP tools, against the database on
// localhost:STUPID_BOT_TEST_DB_PORT. It needs a database without anything in it.
func TestMCPIssueWork(t *testing.T) {
	port, _ := strconv.Atoi(os.Getenv("STUPID_BOT_TEST_DB_PORT"))
	if port == 0 {
		t.Skip("STUPID_BOT_TEST_DB_PORT isn't set")
	}
	cfg := DefaultConfig()
	cfg.Database.Port = port
	cfg.Storage.Path = t.TempDir()
	cfg.OAuth.PublicURL = "https://stupid.example"
	database, err := db.New(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	b := &Bot{Config: cfg, Database: database}
	ctx := context.Background()

	issue, err := database.CreateIssue(ctx, dbsqlc.CreateIssueParams{Title: "Share page misses files", Description: "Comment files don't show on the share page."})
	if err != nil {
		t.Fatal(err)
	}
	code := "abc123"
	if _, err = database.SetIssueShareCode(ctx, dbsqlc.SetIssueShareCodeParams{ID: issue.ID, ShareCode: &code}); err != nil {
		t.Fatal(err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "test"}, nil)
	b.addMCPTools(server)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err = server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "agent"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}

	call := func(tool string, args map[string]any) string {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		var text strings.Builder
		for _, c := range result.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text.WriteString(tc.Text)
			}
		}
		if result.IsError {
			t.Fatalf("%s failed: %s", tool, text.String())
		}
		return text.String()
	}

	id := strconv.FormatInt(issue.ID, 10)
	// The issue can be given every way someone would.
	for _, ref := range []string{id, "#" + id, "https://stupid.example/issues/" + id + "?x=1", "https://stupid.example/shared/issues/" + code} {
		if out := call("get_issue", map[string]any{"issue": ref}); !strings.Contains(out, "Comment files don't show on the share page.") {
			t.Fatalf("get_issue %q: %s", ref, out)
		}
	}

	call("update_issue", map[string]any{"id": issue.ID, "status": "in_progress"})
	out := call("comment_on_issue", map[string]any{
		"id":      issue.ID,
		"content": "Found it, here is a fix.",
		"files": []map[string]any{
			{"filename": "fix.patch", "text": "--- a/share.vue\n+++ b/share.vue\n"},
			{"filename": "shot.png", "base64": base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake"))},
			{"filename": "report.pdf", "base64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 fake"))},
		},
	})
	var got struct {
		Issue    mcpIssue     `json:"issue"`
		Comments []mcpComment `json:"comments"`
	}
	if err = json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Issue.Status != "in_progress" || len(got.Comments) != 1 || len(got.Comments[0].Attachments) != 3 {
		t.Fatalf("after commenting: %s", out)
	}
	if got.Issue.CreatedByAgent != "" {
		t.Fatalf("an issue made on the website shows an agent: %+v", got.Issue)
	}
	// The agent wrote it, not the user it acts for. This one has no name, like a client that registered without one.
	if got.Comments[0].Author != "AI agent (bot)" {
		t.Fatalf("an agent's comment is written by %q", got.Comments[0].Author)
	}
	for _, a := range got.Comments[0].Attachments {
		t.Logf("attachment %s %s %d bytes", a.Filename, a.ContentType, a.Size)
	}

	// Every kind of file can be read back.
	for _, a := range got.Comments[0].Attachments {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_attachment", Arguments: map[string]any{"key": a.Key}})
		if err != nil || result.IsError {
			t.Fatalf("get_attachment %s: %v %+v", a.Filename, err, result)
		}
		kinds := make([]string, len(result.Content))
		for i, c := range result.Content {
			switch c := c.(type) {
			case *mcp.TextContent:
				kinds[i] = "text"
			case *mcp.ImageContent:
				kinds[i] = "image " + c.MIMEType
			case *mcp.EmbeddedResource:
				kinds[i] = "resource " + c.Resource.MIMEType + " " + string(c.Resource.Blob)
			}
		}
		t.Logf("get_attachment %s -> %v", a.Filename, kinds)
	}

	// An agent waiting for an answer wakes up when someone comments, and not for its own comments.
	answered := make(chan string, 1)
	go func() { answered <- call("wait_for_issue_comment", map[string]any{"id": issue.ID}) }()
	time.Sleep(200 * time.Millisecond)
	call("comment_on_issue", map[string]any{"id": issue.ID, "content": "Still on it."})
	select {
	case out := <-answered:
		t.Fatalf("woke up for its own comment: %s", out)
	case <-time.After(200 * time.Millisecond):
	}
	answer, err := database.CreateComment(ctx, dbsqlc.CreateCommentParams{IssueID: issue.ID, Content: "Yes, the share page too."})
	if err != nil {
		t.Fatal(err)
	}
	b.NotifyComment(issue, answer, 0, UserActor(0))
	select {
	case out := <-answered:
		if !strings.Contains(out, "Yes, the share page too.") || !strings.Contains(out, "New comments") {
			t.Fatalf("wait_for_issue_comment: %s", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("wait_for_issue_comment didn't wake up for the answer")
	}
	// An answer that came before waiting isn't missed, and without one it times out.
	if out := call("wait_for_issue_comment", map[string]any{"issue": "#" + id, "timeout_seconds": 1}); !strings.Contains(out, "Yes, the share page too.") {
		t.Fatalf("missed the answer since the agent's last comment: %s", out)
	}
	call("comment_on_issue", map[string]any{"id": issue.ID, "content": "Thanks!"})
	if out := call("wait_for_issue_comment", map[string]any{"id": issue.ID, "timeout_seconds": 1}); !strings.Contains(out, "Nobody commented") {
		t.Fatalf("expected a timeout: %s", out)
	}

	// A preview link can be set, shows on the issue and can be removed again. Only http(s) links go.
	if out := call("update_issue", map[string]any{"id": issue.ID, "preview_url": " https://mindless-spider.stupid.topi.lol "}); !strings.Contains(out, `"preview_url": "https://mindless-spider.stupid.topi.lol"`) {
		t.Fatalf("preview not set: %s", out)
	}
	if result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "update_issue", Arguments: map[string]any{"id": issue.ID, "preview_url": "javascript:alert(1)"}}); err != nil || !result.IsError {
		t.Fatalf("expected an error for a bad preview link: %v %+v", err, result)
	}
	if out := call("update_issue", map[string]any{"id": issue.ID, "title": "Share page misses comment files"}); !strings.Contains(out, "preview_url") {
		t.Fatalf("preview went away when changing the title: %s", out)
	}
	if out := call("update_issue", map[string]any{"id": issue.ID, "preview_url": ""}); strings.Contains(out, "preview_url") {
		t.Fatalf("preview not removed: %s", out)
	}

	call("update_issue", map[string]any{"id": issue.ID, "status": "closed"})
	if err = json.Unmarshal([]byte(call("get_issue", map[string]any{"id": issue.ID})), &got); err != nil || got.Issue.Status != "closed" {
		t.Fatalf("not closed: %v %+v", err, got.Issue)
	}

	prompt, err := session.GetPrompt(ctx, &mcp.GetPromptParams{Name: "work_on_issue", Arguments: map[string]string{"issue": "#" + id}})
	if err != nil || len(prompt.Messages) != 1 || !strings.Contains(prompt.Messages[0].Content.(*mcp.TextContent).Text, "issue #"+id) {
		t.Fatalf("prompt: %v %+v", err, prompt)
	}

	// Labels go in and filter the list.
	if out := call("create_issue", map[string]any{"title": "Add dark mode", "projects": []string{"website"}, "labels": []string{"feature", "Feature"}}); !strings.Contains(out, `"created_by_agent": "AI agent (bot)"`) {
		t.Fatalf("an issue an agent made doesn't say so: %s", out)
	}
	var listed struct {
		Issues []mcpIssue `json:"issues"`
	}
	if err = json.Unmarshal([]byte(call("list_issues", map[string]any{"label": "FEATURE", "status": "all"})), &listed); err != nil ||
		len(listed.Issues) != 1 || listed.Issues[0].Title != "Add dark mode" || !reflect.DeepEqual(listed.Issues[0].Labels, []string{"feature"}) {
		t.Fatalf("labels: %v %+v", err, listed)
	}
	if out = call("list_projects", nil); !strings.Contains(out, `"feature"`) {
		t.Fatalf("list_projects has no labels: %s", out)
	}

	// Wrong references explain themselves.
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_issue", Arguments: map[string]any{"issue": "https://stupid.example/shared/issues/nope"}})
	if err != nil || !result.IsError {
		t.Fatalf("expected an error for a bad share link: %v", err)
	}
}
