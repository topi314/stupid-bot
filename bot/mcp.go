package bot

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
	"github.com/topi314/stupid-bot/internal/version"
)

// The MCP server lets AI clients like Claude manage the notes and issues, and read the bot's status and counters. See
// mcp_oauth.go for how it is logged in to.

func (b *Bot) mcpHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "stupid-bot", Title: "stupid-bot", Version: version.Version}, &mcp.ServerOptions{
		Instructions: "stupid-bot is a Discord bot with notes and a little issue tracker. Notes are saved texts sent with /note in " +
			"Discord. Issues have a title, a description, a status (open, in_progress, closed), projects (what it belongs to, like an app) and labels (what kind of issue it is, like bug), both free-form tags that list_projects lists, comments and files. Text uses " +
			"Discord markdown, <:name:id> custom emojis and <@id>/<#id> mentions.\n\n" +
			"When asked to work on an issue, which can be given by its number or a link to it: read it with get_issue, " +
			"including its comments and files (get_attachment), and mark it in_progress with update_issue. Keep the issue " +
			"up to date with comment_on_issue, which can attach files like screenshots, logs or patches. When the work has " +
			"something to try out in a browser and you can make it reachable, for example with a dev-expose command, set " +
			"the link as the issue's preview_url with update_issue: the user gets it as a button in Discord. Previews need a " +
			"login, share_preview makes a link for people without one when asked to. When something is " +
			"unclear, ask in a comment and wait for the answer with wait_for_issue_comment, calling it again when it times out. When done, comment " +
			"what was done and close it by setting the status to closed.",
	})
	b.addMCPTools(server)

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		// Tokens are checked on every request, the sessions only keep the protocol state.
		Stateless:    true,
		JSONResponse: true,
	})
	return auth.RequireBearerToken(b.verifyMCPToken, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: b.publicBase() + "/.well-known/oauth-protected-resource",
	})(handler)
}

// mcpUser is who the token of a tool call belongs to.
func mcpUser(ctx context.Context) snowflake.ID {
	if info := auth.TokenInfoFromContext(ctx); info != nil {
		id, _ := snowflake.Parse(info.UserID)
		return id
	}
	return 0
}

const mcpAgentKey = "agent"

// maxAgentName caps the name an MCP client registered with, where it shows as the author.
const maxAgentName = 50

// mcpAgent is the name of the MCP client making the call, like "Claude Code", or "AI agent" when it has none.
func mcpAgent(ctx context.Context) string {
	return agentName(func() string {
		if info := auth.TokenInfoFromContext(ctx); info != nil {
			name, _ := info.Extra[mcpAgentKey].(string)
			return name
		}
		return ""
	}())
}

// agentName is a name an MCP client registered with, cleaned up to show as the author.
func agentName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "AI agent"
	}
	return shorten(name, maxAgentName)
}

// jsonResult answers a tool call with v as JSON.
func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}

// toolError tells the AI what went wrong, so it can fix its call.
func toolError(format string, args ...any) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, args...)}}}, nil, nil
}

func ptr[T any](v T) *T {
	return &v
}

// The shapes the tools answer with. IDs are strings, since JSON numbers can't hold Discord IDs.

type mcpPerson struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type mcpPlace struct {
	ServerID    string `json:"server_id,omitempty"`
	ServerName  string `json:"server_name,omitempty"`
	ChannelID   string `json:"channel_id,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
}

type mcpAttachment struct {
	Key         string `json:"key"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

type mcpNote struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Content     string          `json:"content"`
	For         *mcpPerson      `json:"for_user,omitempty"`
	Where       *mcpPlace       `json:"where,omitempty"`
	CreatedAt   string          `json:"created_at"`
	Attachments []mcpAttachment `json:"attachments,omitempty"`
}

type mcpComment struct {
	ID      int64  `json:"id"`
	Content string `json:"content"`
	// SourceURL is the Discord message the comment was made from.
	SourceURL   string          `json:"source_url,omitempty"`
	Author      string          `json:"author"`
	CreatedAt   string          `json:"created_at"`
	Attachments []mcpAttachment `json:"attachments,omitempty"`
}

type mcpIssue struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Projects    []string `json:"projects"`
	Labels      []string `json:"labels"`
	Description string   `json:"description,omitempty"`
	// OriginalDescription is set when the AI touched up the description on the website or in Discord.
	OriginalDescription string     `json:"original_description,omitempty"`
	CreatedBy           *mcpPerson `json:"created_by,omitempty"`
	// CreatedByAgent is the AI agent that created the issue for CreatedBy, like "Claude Code (bot)".
	CreatedByAgent string `json:"created_by_agent,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	ClosedAt       string `json:"closed_at,omitempty"`
	URL            string `json:"url,omitempty"`
	ShareURL       string `json:"share_url,omitempty"`
	// PreviewURL is where the work on the issue can be tried out, like a dev server.
	PreviewURL string `json:"preview_url,omitempty"`
	// PreviewShareURL is the link of the issue's newest preview share, which lets people without a login in.
	PreviewShareURL string `json:"preview_share_url,omitempty"`
	// SourceURL is the Discord message the issue was made from.
	SourceURL   string          `json:"source_url,omitempty"`
	Comments    int64           `json:"comment_count"`
	Attachments []mcpAttachment `json:"attachments,omitempty"`
}

const timeLayout = "2006-01-02T15:04:05Z07:00"

func formatTime(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format(timeLayout)
}

func mcpAttachments(attachments []attachmentResponse) []mcpAttachment {
	out := make([]mcpAttachment, len(attachments))
	for i, a := range attachments {
		out[i] = mcpAttachment{Key: a.Key, Filename: a.Filename, ContentType: a.ContentType, Size: a.Size}
	}
	return out
}

func (b *Bot) person(names names, id int64) *mcpPerson {
	if id <= 0 {
		return nil
	}
	key := snowflake.ID(id).String()
	return &mcpPerson{ID: key, Name: names.Users[key].Name}
}

func (b *Bot) mcpIssue(issue dbsqlc.Issue, names names, comments int64, attachments []attachmentResponse) mcpIssue {
	out := mcpIssue{
		ID:          issue.ID,
		Title:       issue.Title,
		Status:      issue.Status,
		Projects:    issue.Projects,
		Labels:      issue.Labels,
		Description: issue.Description,
		CreatedBy:   b.person(names, issue.CreatedBy),
		CreatedAt:   formatTime(issue.CreatedAt),
		UpdatedAt:   formatTime(issue.UpdatedAt),
		ClosedAt:    formatTime(issue.ClosedAt),
		Comments:    comments,
		Attachments: mcpAttachments(attachments),
	}
	if issue.OriginalDescription != nil {
		out.OriginalDescription = *issue.OriginalDescription
	}
	if issue.SourceURL != nil {
		out.SourceURL = *issue.SourceURL
	}
	if issue.PreviewURL != nil {
		out.PreviewURL = *issue.PreviewURL
	}
	if issue.CreatedByAgent != nil {
		out.CreatedByAgent = agentName(*issue.CreatedByAgent) + " (bot)"
	}
	if base := b.publicBase(); base != "" {
		out.URL = fmt.Sprintf("%s/issues/%d", base, issue.ID)
		if issue.ShareCode != nil {
			out.ShareURL = fmt.Sprintf("%s/shared/issues/%s", base, *issue.ShareCode)
		}
	}
	return out
}

// Tool inputs. The descriptions are what the AI reads.

type listNotesInput struct {
	Query     string `json:"query,omitempty" jsonschema:"Only notes whose name or content contains this, ignoring case"`
	ServerID  string `json:"server_id,omitempty" jsonschema:"Only notes made in this Discord server"`
	ChannelID string `json:"channel_id,omitempty" jsonschema:"Only notes made in this Discord channel"`
	UserID    string `json:"user_id,omitempty" jsonschema:"Only notes made for this Discord user"`
}

type noteRef struct {
	ID   int64  `json:"id,omitempty" jsonschema:"The note's ID"`
	Name string `json:"name,omitempty" jsonschema:"The note's name, when the ID isn't known"`
}

type createNoteInput struct {
	Name    string `json:"name" jsonschema:"A short unique name, which /note in Discord sends it by"`
	Content string `json:"content" jsonschema:"The note's text, Discord markdown works"`
}

type updateNoteInput struct {
	ID      int64   `json:"id" jsonschema:"The note's ID"`
	Name    *string `json:"name,omitempty" jsonschema:"A new name, left as it is when not given"`
	Content *string `json:"content,omitempty" jsonschema:"New text, left as it is when not given"`
}

type idInput struct {
	ID int64 `json:"id" jsonschema:"The ID"`
}

type listIssuesInput struct {
	Status  string `json:"status,omitempty" jsonschema:"open, in_progress, closed, active (open and in progress, the default) or all"`
	Query   string `json:"query,omitempty" jsonschema:"Only issues whose title or description contains this, ignoring case"`
	Project string `json:"project,omitempty" jsonschema:"Only issues in this project, ignoring case"`
	Label   string `json:"label,omitempty" jsonschema:"Only issues with this label, ignoring case"`
}

type createIssueInput struct {
	Title       string   `json:"title" jsonschema:"What the issue is about, at most 200 characters"`
	Description string   `json:"description,omitempty" jsonschema:"More details, Discord markdown works"`
	Projects    []string `json:"projects,omitempty" jsonschema:"Projects the issue belongs to, reuse the ones list_projects returns when they fit"`
	Labels      []string `json:"labels,omitempty" jsonschema:"What kind of issue it is, like bug or feature, reuse the labels list_projects returns when they fit"`
}

type updateIssueInput struct {
	ID          int64     `json:"id" jsonschema:"The issue's number"`
	Title       *string   `json:"title,omitempty" jsonschema:"A new title, left as it is when not given"`
	Description *string   `json:"description,omitempty" jsonschema:"A new description, left as it is when not given"`
	Status      *string   `json:"status,omitempty" jsonschema:"open, in_progress or closed, left as it is when not given"`
	Projects    *[]string `json:"projects,omitempty" jsonschema:"The issue's projects, replacing the ones it has, left as they are when not given"`
	Labels      *[]string `json:"labels,omitempty" jsonschema:"The issue's labels, replacing the ones it has, left as they are when not given"`
	PreviewURL  *string   `json:"preview_url,omitempty" jsonschema:"A http(s) link where the work on the issue can be tried out, like a dev server you made reachable. It shows as a button in Discord and on the website. An empty text removes it, left as it is when not given"`
}

type commentInput struct {
	ID      int64          `json:"id" jsonschema:"The issue's number"`
	Content string         `json:"content,omitempty" jsonschema:"The comment, Discord markdown works. Can be left out when it has files"`
	Files   []mcpFileInput `json:"files,omitempty" jsonschema:"Files to attach to the comment, at most 10"`
}

type mcpFileInput struct {
	Filename    string `json:"filename" jsonschema:"The file's name, like screenshot.png or fix.patch"`
	ContentType string `json:"content_type,omitempty" jsonschema:"The file's MIME type, guessed from its name when left out"`
	Text        string `json:"text,omitempty" jsonschema:"The file's content, for text files"`
	Base64      string `json:"base64,omitempty" jsonschema:"The file's content in base64, for other files"`
}

type getIssueInput struct {
	ID    int64  `json:"id,omitempty" jsonschema:"The issue's number"`
	Issue string `json:"issue,omitempty" jsonschema:"The issue's number like 12 or #12, or a link to it on the website or its share link, when id isn't given"`
}

type deleteCommentInput struct {
	IssueID   int64 `json:"issue_id" jsonschema:"The issue's number"`
	CommentID int64 `json:"comment_id" jsonschema:"The comment's ID"`
}

type shareIssueInput struct {
	ID     int64 `json:"id" jsonschema:"The issue's number"`
	Shared bool  `json:"shared" jsonschema:"true to share it with a link anyone can open without logging in, false to turn the link off"`
}

type attachmentInput struct {
	Key string `json:"key" jsonschema:"The attachment's key, from a note or issue"`
}

type emptyInput struct{}

func (b *Bot) addMCPTools(server *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	changes := &mcp.ToolAnnotations{DestructiveHint: ptr(false)}
	destructive := &mcp.ToolAnnotations{DestructiveHint: ptr(true)}

	mcp.AddTool(server, &mcp.Tool{Name: "get_overview", Description: "The bot's status, how many notes, issues, counters and clicks there are, the most clicked /counter buttons and the issues still to do.", Annotations: readOnly}, b.toolOverview)

	mcp.AddTool(server, &mcp.Tool{Name: "list_notes", Description: "Lists notes, optionally filtered by a search text, server, channel or user.", Annotations: readOnly}, b.toolListNotes)
	mcp.AddTool(server, &mcp.Tool{Name: "get_note", Description: "Gets one note by its ID or name, with its attachments.", Annotations: readOnly}, b.toolGetNote)
	mcp.AddTool(server, &mcp.Tool{Name: "create_note", Description: "Creates a note.", Annotations: changes}, b.toolCreateNote)
	mcp.AddTool(server, &mcp.Tool{Name: "update_note", Description: "Changes a note's name or text.", Annotations: changes}, b.toolUpdateNote)
	mcp.AddTool(server, &mcp.Tool{Name: "delete_note", Description: "Deletes a note and its attachments for good.", Annotations: destructive}, b.toolDeleteNote)

	mcp.AddTool(server, &mcp.Tool{Name: "list_issues", Description: "Lists issues, the ones still to do by default, in progress first.", Annotations: readOnly}, b.toolListIssues)
	mcp.AddTool(server, &mcp.Tool{Name: "list_projects", Description: "Lists the projects and labels issues have, the most used first.", Annotations: readOnly}, b.toolListProjects)
	mcp.AddTool(server, &mcp.Tool{Name: "get_issue", Description: "Gets one issue by its number or a link to it, with its whole description, projects, attachments and comments with theirs.", Annotations: readOnly}, b.toolGetIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "create_issue", Description: "Creates an issue.", Annotations: changes}, b.toolCreateIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "update_issue", Description: "Changes an issue's title, description, status, projects, labels or preview link. Closing it means setting the status to closed.", Annotations: changes}, b.toolUpdateIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "wait_for_issue_comment", Description: "Waits until someone comments on an issue, like the answer to a question asked in a comment, and then gets the issue like get_issue does. Comments made through the MCP server don't count. When nobody comments in time it says so, and it can be called again to keep waiting.", Annotations: readOnly}, b.toolWaitForComment)
	mcp.AddTool(server, &mcp.Tool{Name: "comment_on_issue", Description: "Adds a comment to an issue, with files when needed.", Annotations: changes}, b.toolComment)
	mcp.AddTool(server, &mcp.Tool{Name: "delete_comment", Description: "Deletes a comment of an issue and its attachments for good.", Annotations: destructive}, b.toolDeleteComment)
	mcp.AddTool(server, &mcp.Tool{Name: "share_issue", Description: "Shares an issue with a link anyone can open without logging in, where they can read and comment on it, or turns the link off.", Annotations: changes}, b.toolShareIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "delete_issue", Description: "Deletes an issue with its comments and attachments for good. Closing it keeps it around instead.", Annotations: destructive}, b.toolDeleteIssue)

	if b.previewsEnabled() {
		mcp.AddTool(server, &mcp.Tool{Name: "share_preview", Description: "Makes a link that lets people without a login into a preview, like a dev server made reachable with dev-expose, for an issue or not. Each share has its own random code and can run out.", Annotations: changes}, b.toolSharePreview)
		mcp.AddTool(server, &mcp.Tool{Name: "list_preview_shares", Description: "Lists the preview shares with their links.", Annotations: readOnly}, b.toolListPreviewShares)
		mcp.AddTool(server, &mcp.Tool{Name: "unshare_preview", Description: "Deletes a preview share, so its link and who came in with it can't get in anymore.", Annotations: destructive}, b.toolUnsharePreview)
	}

	mcp.AddTool(server, &mcp.Tool{Name: "get_attachment", Description: "Gets a file of a note, issue or comment by its key. Images come back as images, text files as text and other files as their data.", Annotations: readOnly}, b.toolGetAttachment)

	server.AddPrompt(&mcp.Prompt{
		Name:        "work_on_issue",
		Title:       "Work on an issue",
		Description: "Work on an issue of stupid-bot: read it, keep it up to date with comments, ask when something is unclear and close it when done.",
		Arguments: []*mcp.PromptArgument{{
			Name:        "issue",
			Description: "The issue's number, like 12, or a link to it",
			Required:    true,
		}},
	}, b.promptWorkOnIssue)
}

func (b *Bot) toolOverview(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	notes, err := b.Database.CountNotes(ctx)
	if err != nil {
		return nil, nil, err
	}
	stats, err := b.Database.CounterStats(ctx)
	if err != nil {
		return nil, nil, err
	}
	top, err := b.Database.ListTopCounters(ctx, 10)
	if err != nil {
		return nil, nil, err
	}
	counts, err := b.Database.CountIssuesByStatus(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := b.Database.ListIssues(ctx, nil)
	if err != nil {
		return nil, nil, err
	}

	issueCounts := map[string]int64{issues.StatusOpen: 0, issues.StatusInProgress: 0, issues.StatusClosed: 0}
	for _, count := range counts {
		issueCounts[count.Status] = count.Count
	}
	type todo struct {
		ID     int64  `json:"id"`
		Title  string `json:"title"`
		Status string `json:"status"`
	}
	var open []todo
	for _, issue := range all {
		if issue.Status == issues.StatusClosed || len(open) == 20 {
			break
		}
		open = append(open, todo{ID: issue.ID, Title: issue.Title, Status: issue.Status})
	}
	type counter struct {
		ID     int64 `json:"id"`
		Clicks int64 `json:"clicks"`
	}
	topCounters := make([]counter, len(top))
	for i, c := range top {
		topCounters[i] = counter{ID: c.ID, Clicks: c.Count}
	}

	info := b.botInfo(ctx)
	return jsonResult(map[string]any{
		"bot": map[string]any{
			"name":       info.Name,
			"connected":  info.Connected,
			"latency_ms": info.LatencyMS,
			"commands":   info.Commands,
			"version":    info.Version,
			"commit":     info.Commit,
			"started_at": info.StartedAt,
		},
		"notes":        notes,
		"issues":       issueCounts,
		"counters":     stats.Counters,
		"clicks":       stats.Clicks,
		"top_counters": topCounters,
		"open_issues":  open,
	})
}

func parseOptionalID(raw string) (*int64, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := snowflake.Parse(raw)
	if err != nil {
		return nil, err
	}
	v := int64(id)
	return &v, nil
}

// mcpNotes adds the attachments and names to notes.
func (b *Bot) mcpNotes(ctx context.Context, notes []dbsqlc.Note) ([]mcpNote, error) {
	ids := make([]int64, len(notes))
	for i, note := range notes {
		ids[i] = note.ID
	}
	attachments, err := b.Database.ListNoteAttachments(ctx, ids)
	if err != nil {
		return nil, err
	}
	byNote := attachmentsBy(attachments, func(a dbsqlc.Attachment) *int64 { return a.NoteID })

	var request nameRequest
	for _, note := range notes {
		request.user(note.UserID)
		request.channel(note.ChannelID)
		request.guild(note.GuildID)
	}
	names := b.resolveNames(ctx, request)

	out := make([]mcpNote, len(notes))
	for i, note := range notes {
		out[i] = mcpNote{
			ID:          note.ID,
			Name:        note.Name,
			Content:     note.Content,
			For:         b.person(names, note.UserID),
			CreatedAt:   formatTime(note.CreatedAt),
			Attachments: mcpAttachments(byNote[note.ID]),
		}
		if note.GuildID > 0 || note.ChannelID > 0 {
			place := &mcpPlace{}
			if note.GuildID > 0 {
				place.ServerID = snowflake.ID(note.GuildID).String()
				place.ServerName = names.Guilds[place.ServerID].Name
			}
			if note.ChannelID > 0 {
				place.ChannelID = snowflake.ID(note.ChannelID).String()
				place.ChannelName = names.Channels[place.ChannelID].Name
			}
			out[i].Where = place
		}
	}
	return out, nil
}

func (b *Bot) toolListNotes(ctx context.Context, _ *mcp.CallToolRequest, in listNotesInput) (*mcp.CallToolResult, any, error) {
	var params dbsqlc.ListNotesParams
	var err error
	if params.GuildID, err = parseOptionalID(in.ServerID); err != nil {
		return toolError("server_id isn't a Discord ID")
	}
	if params.ChannelID, err = parseOptionalID(in.ChannelID); err != nil {
		return toolError("channel_id isn't a Discord ID")
	}
	if params.UserID, err = parseOptionalID(in.UserID); err != nil {
		return toolError("user_id isn't a Discord ID")
	}
	notes, err := b.Database.ListNotes(ctx, params)
	if err != nil {
		return nil, nil, err
	}
	if query := strings.ToLower(strings.TrimSpace(in.Query)); query != "" {
		filtered := notes[:0]
		for _, note := range notes {
			if strings.Contains(strings.ToLower(note.Name), query) || strings.Contains(strings.ToLower(note.Content), query) {
				filtered = append(filtered, note)
			}
		}
		notes = filtered
	}
	out, err := b.mcpNotes(ctx, notes)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"notes": out, "count": len(out)})
}

func (b *Bot) findNote(ctx context.Context, ref noteRef) (dbsqlc.Note, error) {
	if ref.ID > 0 {
		return b.Database.GetNote(ctx, ref.ID)
	}
	return b.Database.GetNoteByName(ctx, ref.Name)
}

func (b *Bot) toolGetNote(ctx context.Context, _ *mcp.CallToolRequest, in noteRef) (*mcp.CallToolResult, any, error) {
	if in.ID <= 0 && in.Name == "" {
		return toolError("Give the note's id or name")
	}
	note, err := b.findNote(ctx, in)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no such note")
	}
	if err != nil {
		return nil, nil, err
	}
	out, err := b.mcpNotes(ctx, []dbsqlc.Note{note})
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(out[0])
}

func validateNote(name string, content string) (string, string) {
	request := noteRequest{Name: name, Content: content}
	msg := request.validate()
	return request.Name, msg
}

func (b *Bot) toolCreateNote(ctx context.Context, _ *mcp.CallToolRequest, in createNoteInput) (*mcp.CallToolResult, any, error) {
	name, msg := validateNote(in.Name, in.Content)
	if msg != "" {
		return toolError("%s", msg)
	}
	note, err := b.Database.CreateNote(ctx, dbsqlc.CreateNoteParams{Name: name, Content: in.Content})
	if isUniqueViolation(err) {
		return toolError("A note named %q already exists", name)
	}
	if err != nil {
		return nil, nil, err
	}
	out, err := b.mcpNotes(ctx, []dbsqlc.Note{note})
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(out[0])
}

func (b *Bot) toolUpdateNote(ctx context.Context, _ *mcp.CallToolRequest, in updateNoteInput) (*mcp.CallToolResult, any, error) {
	note, err := b.Database.GetNote(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no note %d", in.ID)
	}
	if err != nil {
		return nil, nil, err
	}
	name, content := note.Name, note.Content
	if in.Name != nil {
		name = *in.Name
	}
	if in.Content != nil {
		content = *in.Content
	}
	name, msg := validateNote(name, content)
	if msg != "" {
		return toolError("%s", msg)
	}
	note, err = b.Database.UpdateNote(ctx, dbsqlc.UpdateNoteParams{ID: in.ID, Name: name, Content: content})
	if isUniqueViolation(err) {
		return toolError("A note named %q already exists", name)
	}
	if err != nil {
		return nil, nil, err
	}
	out, err := b.mcpNotes(ctx, []dbsqlc.Note{note})
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(out[0])
}

func (b *Bot) toolDeleteNote(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, any, error) {
	attachments, err := b.Database.ListNoteAttachments(ctx, []int64{in.ID})
	if err != nil {
		return nil, nil, err
	}
	deleted, err := b.Database.DeleteNote(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	if deleted == 0 {
		return toolError("There is no note %d", in.ID)
	}
	b.DeleteAttachmentFiles(attachments)
	return jsonResult(map[string]any{"deleted": true, "id": in.ID})
}

func (b *Bot) toolListIssues(ctx context.Context, _ *mcp.CallToolRequest, in listIssuesInput) (*mcp.CallToolResult, any, error) {
	status := in.Status
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "all" && !issues.ValidStatus(status) {
		return toolError("status has to be open, in_progress, closed, active or all")
	}
	all, err := b.Database.ListIssues(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	project := strings.TrimPrefix(strings.TrimSpace(in.Project), "#")
	label := strings.TrimPrefix(strings.TrimSpace(in.Label), "#")
	var list []dbsqlc.Issue
	for _, issue := range all {
		if (status == "active" && issue.Status == issues.StatusClosed) || (status != "active" && status != "all" && issue.Status != status) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(issue.Title), query) && !strings.Contains(strings.ToLower(issue.Description), query) {
			continue
		}
		if project != "" && !slices.ContainsFunc(issue.Projects, func(p string) bool { return strings.EqualFold(p, project) }) {
			continue
		}
		if label != "" && !slices.ContainsFunc(issue.Labels, func(l string) bool { return strings.EqualFold(l, label) }) {
			continue
		}
		list = append(list, issue)
	}

	responses, names, err := b.issueResponses(ctx, list)
	if err != nil {
		return nil, nil, err
	}
	out := make([]mcpIssue, len(list))
	for i, issue := range list {
		out[i] = b.mcpIssue(issue, names, responses[i].Comments, responses[i].Attachments)
		// The list stays short, get_issue has the whole description.
		out[i].Description = shorten(out[i].Description, 200)
	}
	return jsonResult(map[string]any{"issues": out, "count": len(out)})
}

func shorten(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "…"
}

func (b *Bot) getIssueResult(ctx context.Context, id int64) (*mcp.CallToolResult, any, error) {
	issue, err := b.Database.GetIssue(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no issue #%d", id)
	}
	if err != nil {
		return nil, nil, err
	}
	responses, names, err := b.issueResponses(ctx, []dbsqlc.Issue{issue})
	if err != nil {
		return nil, nil, err
	}
	out := b.mcpIssue(issue, names, responses[0].Comments, responses[0].Attachments)
	if responses[0].PreviewShare != nil {
		out.PreviewShareURL = responses[0].PreviewShare.Link
	}

	comments, err := b.Database.ListComments(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	commentIDs := make([]int64, len(comments))
	var request nameRequest
	for i, comment := range comments {
		commentIDs[i] = comment.ID
		request.user(comment.AuthorID)
	}
	attachments, err := b.Database.ListCommentAttachments(ctx, commentIDs)
	if err != nil {
		return nil, nil, err
	}
	byComment := attachmentsBy(attachments, func(a dbsqlc.Attachment) *int64 { return a.CommentID })
	commentNames := b.resolveNames(ctx, request)
	outComments := make([]mcpComment, len(comments))
	for i, comment := range comments {
		author := "the website"
		switch {
		case comment.ViaBot:
			author = agentName(comment.AuthorName)
		case comment.ViaShare && comment.AuthorName != "":
			author = comment.AuthorName + " (through the share link)"
		case comment.ViaShare:
			author = "someone through the share link"
		case comment.AuthorID > 0:
			author = commentNames.Users[snowflake.ID(comment.AuthorID).String()].Name
			if author == "" {
				author = snowflake.ID(comment.AuthorID).String()
			}
		}
		if comment.ViaBot {
			author += " (bot)"
		}
		var source string
		if comment.SourceURL != nil {
			source = *comment.SourceURL
		}
		outComments[i] = mcpComment{
			ID:          comment.ID,
			Content:     comment.Content,
			SourceURL:   source,
			Author:      author,
			CreatedAt:   formatTime(comment.CreatedAt),
			Attachments: mcpAttachments(byComment[comment.ID]),
		}
	}
	return jsonResult(map[string]any{"issue": out, "comments": outComments})
}

func (b *Bot) toolListProjects(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	projects, err := b.Database.ListProjects(ctx)
	if err != nil {
		return nil, nil, err
	}
	labels, err := b.Database.ListLabels(ctx)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(map[string]any{"projects": projects, "labels": labels})
}

func (b *Bot) toolGetIssue(ctx context.Context, _ *mcp.CallToolRequest, in getIssueInput) (*mcp.CallToolResult, any, error) {
	id := in.ID
	if id == 0 {
		var msg string
		var err error
		if id, msg, err = b.issueIDFrom(ctx, in.Issue); msg != "" || err != nil {
			if err != nil {
				return nil, nil, err
			}
			return toolError("%s", msg)
		}
	}
	return b.getIssueResult(ctx, id)
}

// issueIDFrom finds the issue someone means: its number like 12 or #12, a link to its page like
// https://stupid.topi.lol/issues/12, or its share link. msg says what is wrong when it can't.
func (b *Bot) issueIDFrom(ctx context.Context, ref string) (int64, string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, "Give the issue's number or a link to it", nil
	}
	// Links can have a query or a fragment, like ?comment=3.
	if i := strings.IndexAny(ref, "?#"); i > 0 {
		ref = ref[:i]
	}
	ref = strings.TrimSuffix(ref, "/")
	if _, code, ok := strings.Cut(ref, "/shared/issues/"); ok {
		issue, err := b.Database.GetIssueByShareCode(ctx, &code)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "That share link doesn't work anymore", nil
		}
		return issue.ID, "", err
	}
	if _, after, ok := strings.Cut(ref, "/issues/"); ok {
		ref = after
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(ref, "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Sprintf("%q isn't an issue number or a link to an issue", ref), nil
	}
	return id, "", nil
}

func (b *Bot) promptWorkOnIssue(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	ref := req.Params.Arguments["issue"]
	return &mcp.GetPromptResult{
		Description: "Work on issue " + ref,
		Messages: []*mcp.PromptMessage{{
			Role: "user",
			Content: &mcp.TextContent{Text: fmt.Sprintf(`Work on the stupid-bot issue %s.

1. Read it with get_issue: its description, its comments and their files. Look at files that matter with get_attachment.
2. Mark it in_progress with update_issue, and say in a comment what you are going to do.
3. Do the work. Comment on progress worth knowing about, and attach files like screenshots, logs or patches to the comments when they help. When there is something to try out in a browser and you can make it reachable, for example with dev-expose, set it as the issue's preview_url with update_issue so I can open it from Discord, and remove it when it stops working.
4. When something is unclear or there is a decision to make, ask in a comment and wait for my answer with wait_for_issue_comment, calling it again when it times out. Don't guess on things that matter.
5. When done, comment what you did and how to check it, then close the issue by setting its status to closed.`, ref)},
		}},
	}, nil
}

func (b *Bot) toolCreateIssue(ctx context.Context, _ *mcp.CallToolRequest, in createIssueInput) (*mcp.CallToolResult, any, error) {
	title, description, msg := issues.Validate(in.Title, in.Description)
	if msg != "" {
		return toolError("%s", msg)
	}
	issue, err := b.Database.CreateIssue(ctx, dbsqlc.CreateIssueParams{
		Title:       title,
		Description: description,
		CreatedBy:   int64(mcpUser(ctx)),
		// The agent created it, for the user.
		CreatedByAgent: ptr(mcpAgent(ctx)),
		Projects:       issues.CleanTags(in.Projects),
		Labels:         issues.CleanTags(in.Labels),
	})
	if err == nil {
		b.NotifyNewIssue(issue, mcpActor(ctx))
	}
	if err != nil {
		return nil, nil, err
	}
	return b.getIssueResult(ctx, issue.ID)
}

func (b *Bot) toolUpdateIssue(ctx context.Context, _ *mcp.CallToolRequest, in updateIssueInput) (*mcp.CallToolResult, any, error) {
	issue, err := b.Database.GetIssue(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no issue #%d", in.ID)
	}
	if err != nil {
		return nil, nil, err
	}
	title, description, status := issue.Title, issue.Description, issue.Status
	if in.Title != nil {
		title = *in.Title
	}
	if in.Description != nil {
		description = *in.Description
	}
	if in.Status != nil {
		status = *in.Status
	}
	if !issues.ValidStatus(status) {
		return toolError("status has to be open, in_progress or closed")
	}
	title, description, msg := issues.Validate(title, description)
	if msg != "" {
		return toolError("%s", msg)
	}
	var projects, labels []string
	if in.Projects != nil {
		projects = issues.CleanTags(*in.Projects)
	}
	if in.Labels != nil {
		labels = issues.CleanTags(*in.Labels)
	}
	var preview *string
	if in.PreviewURL != nil {
		if preview, msg = cleanPreviewURL(*in.PreviewURL); msg != "" {
			return toolError("%s", msg)
		}
	}
	updated, err := b.Database.UpdateIssue(ctx, dbsqlc.UpdateIssueParams{ID: in.ID, Title: title, Description: description, Status: status, Projects: projects, Labels: labels})
	if err != nil {
		return nil, nil, err
	}
	if in.PreviewURL != nil && !samePreview(issue.PreviewURL, preview) {
		if updated, err = b.Database.SetIssuePreview(ctx, dbsqlc.SetIssuePreviewParams{ID: in.ID, PreviewURL: preview}); err != nil {
			return nil, nil, err
		}
		if preview != nil {
			b.NotifyPreview(updated, mcpActor(ctx))
		}
	}
	b.NotifyStatus(updated, issue.Status, mcpActor(ctx))
	return b.getIssueResult(ctx, in.ID)
}

func (b *Bot) toolComment(ctx context.Context, _ *mcp.CallToolRequest, in commentInput) (*mcp.CallToolResult, any, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" && len(in.Files) == 0 {
		return toolError("A comment needs some text or a file")
	}
	if len(content) > issues.MaxDescription {
		return toolError("The comment can be at most %d characters long", issues.MaxDescription)
	}
	files, msg := decodeMCPFiles(in.Files)
	if msg != "" {
		return toolError("%s", msg)
	}
	// Only bots like AI agents use the MCP server, so their comments are labelled as such and written by the agent,
	// with the user it acts for kept as the author ID.
	comment, err := b.Database.CreateComment(ctx, dbsqlc.CreateCommentParams{IssueID: in.ID, Content: content, AuthorID: int64(mcpUser(ctx)), AuthorName: mcpAgent(ctx), ViaBot: true})
	if err != nil {
		if isForeignKeyViolation(err) {
			return toolError("There is no issue #%d", in.ID)
		}
		return nil, nil, err
	}
	for _, file := range files {
		if _, err = b.StoreFile(ctx, CommentOwner(comment.ID), file.name, file.contentType, bytes.NewReader(file.data), nil, nil); err != nil {
			return nil, nil, fmt.Errorf("failed to save %s: %w", file.name, err)
		}
	}
	if err = b.Database.TouchIssue(ctx, in.ID); err != nil {
		return nil, nil, err
	}
	if issue, err := b.Database.GetIssue(ctx, in.ID); err == nil {
		b.NotifyComment(issue, comment, len(files), mcpActor(ctx))
	}
	return b.getIssueResult(ctx, in.ID)
}

// cleanPreviewURL checks a preview link, nil when it is empty. msg says what is wrong with it.
func cleanPreviewURL(raw string) (*string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(raw) > 2000 {
		return nil, "preview_url has to be a http(s) link"
	}
	return &raw, ""
}

func samePreview(a *string, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// mcpActor is the bot using the MCP server for its user, for the notifications.
func mcpActor(ctx context.Context) Actor {
	return Actor{UserID: mcpUser(ctx), Bot: true, BotName: mcpAgent(ctx)}
}

type mcpFile struct {
	name        string
	contentType string
	data        []byte
}

// decodeMCPFiles reads the files an AI attaches. msg says what is wrong with them.
func decodeMCPFiles(in []mcpFileInput) ([]mcpFile, string) {
	if len(in) > maxUploadFiles {
		return nil, fmt.Sprintf("A comment can have at most %d files", maxUploadFiles)
	}
	files := make([]mcpFile, 0, len(in))
	for _, f := range in {
		name := filepath.Base(strings.TrimSpace(f.Filename))
		if name == "" || name == "." || name == "/" {
			return nil, "Every file needs a filename"
		}
		var data []byte
		switch {
		case f.Base64 != "" && f.Text != "":
			return nil, fmt.Sprintf("%s has both text and base64, give only one", name)
		case f.Base64 != "":
			var err error
			if data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(f.Base64)); err != nil {
				return nil, fmt.Sprintf("%s isn't valid base64", name)
			}
		default:
			data = []byte(f.Text)
		}
		if len(data) > maxAttachmentSize {
			return nil, fmt.Sprintf("%s is bigger than %d MB", name, maxAttachmentSize>>20)
		}
		contentType := f.ContentType
		if contentType == "" {
			contentType = mime.TypeByExtension(filepath.Ext(name))
		}
		if contentType == "" {
			contentType = http.DetectContentType(data)
		}
		files = append(files, mcpFile{name: name, contentType: contentType, data: data})
	}
	return files, ""
}

func (b *Bot) toolDeleteComment(ctx context.Context, _ *mcp.CallToolRequest, in deleteCommentInput) (*mcp.CallToolResult, any, error) {
	attachments, err := b.Database.ListCommentAttachments(ctx, []int64{in.CommentID})
	if err != nil {
		return nil, nil, err
	}
	deleted, err := b.Database.DeleteComment(ctx, dbsqlc.DeleteCommentParams{ID: in.CommentID, IssueID: in.IssueID})
	if err != nil {
		return nil, nil, err
	}
	if deleted == 0 {
		return toolError("Issue #%d has no comment %d", in.IssueID, in.CommentID)
	}
	b.DeleteAttachmentFiles(attachments)
	return b.getIssueResult(ctx, in.IssueID)
}

func (b *Bot) toolShareIssue(ctx context.Context, _ *mcp.CallToolRequest, in shareIssueInput) (*mcp.CallToolResult, any, error) {
	issue, err := b.Database.GetIssue(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no issue #%d", in.ID)
	}
	if err != nil {
		return nil, nil, err
	}
	var code *string
	if in.Shared {
		// Sharing it again keeps the link.
		code = issue.ShareCode
		if code == nil {
			code = ptr(rand.Text())
		}
	}
	if _, err = b.Database.SetIssueShareCode(ctx, dbsqlc.SetIssueShareCodeParams{ID: in.ID, ShareCode: code}); err != nil {
		return nil, nil, err
	}
	return b.getIssueResult(ctx, in.ID)
}

func (b *Bot) toolDeleteIssue(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, any, error) {
	attachments, err := b.Database.ListAllIssueAttachments(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	deleted, err := b.Database.DeleteIssue(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	if deleted == 0 {
		return toolError("There is no issue #%d", in.ID)
	}
	b.DeleteAttachmentFiles(attachments)
	return jsonResult(map[string]any{"deleted": true, "id": in.ID})
}

const (
	// maxMCPImage is the biggest image get_attachment sends, bigger ones are too much for a model to look at.
	maxMCPImage = 5 << 20
	// maxMCPText is the most of a text file get_attachment sends.
	maxMCPText = 100 << 10
)

func (b *Bot) toolGetAttachment(ctx context.Context, _ *mcp.CallToolRequest, in attachmentInput) (*mcp.CallToolResult, any, error) {
	var key pgtype.UUID
	if err := key.Scan(in.Key); err != nil {
		return toolError("That isn't an attachment key")
	}
	attachment, err := b.Database.GetAttachmentByKey(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no such attachment")
	}
	if err != nil {
		return nil, nil, err
	}
	info := fmt.Sprintf("%s (%s, %d bytes)", attachment.Filename, attachment.ContentType, attachment.Size)

	isImage := strings.HasPrefix(attachment.ContentType, "image/") && !strings.Contains(attachment.ContentType, "svg")
	isText := strings.HasPrefix(attachment.ContentType, "text/") || attachment.ContentType == "application/json" ||
		strings.HasSuffix(attachment.ContentType, "+json") || strings.HasSuffix(attachment.ContentType, "+xml") || attachment.ContentType == "image/svg+xml"
	if !isText && attachment.Size > maxMCPImage {
		return toolError("%s is too big to get here, files can be at most %d MB", info, maxMCPImage>>20)
	}

	file, err := b.OpenAttachment(attachment.ID)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		_ = file.Close()
	}()
	limit := int64(maxMCPImage)
	if isText {
		limit = maxMCPText
	}
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, nil, err
	}

	if isImage {
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: info},
			&mcp.ImageContent{Data: data, MIMEType: attachment.ContentType},
		}}, nil, nil
	}
	if !isText {
		// Other files, like PDFs or archives, come as their data.
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: info},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
				URI:      "stupid-bot://attachments/" + in.Key + "/" + url.PathEscape(attachment.Filename),
				MIMEType: attachment.ContentType,
				Blob:     data,
			}},
		}}, nil, nil
	}
	text := string(data)
	if attachment.Size > maxMCPText {
		text += fmt.Sprintf("\n\n[cut off after %d KB]", maxMCPText>>10)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: info + "\n\n" + text}}}, nil, nil
}
