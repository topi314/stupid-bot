package bot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
			"Discord. Issues have a title, a description, a status (open, in_progress, closed), comments and files. Text uses " +
			"Discord markdown, <:name:id> custom emojis and <@id>/<#id> mentions.",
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
	ID          int64           `json:"id"`
	Content     string          `json:"content"`
	Author      string          `json:"author"`
	CreatedAt   string          `json:"created_at"`
	Attachments []mcpAttachment `json:"attachments,omitempty"`
}

type mcpIssue struct {
	ID          int64           `json:"id"`
	Title       string          `json:"title"`
	Status      string          `json:"status"`
	Description string          `json:"description,omitempty"`
	CreatedBy   *mcpPerson      `json:"created_by,omitempty"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
	ClosedAt    string          `json:"closed_at,omitempty"`
	URL         string          `json:"url,omitempty"`
	ShareURL    string          `json:"share_url,omitempty"`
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
		Description: issue.Description,
		CreatedBy:   b.person(names, issue.CreatedBy),
		CreatedAt:   formatTime(issue.CreatedAt),
		UpdatedAt:   formatTime(issue.UpdatedAt),
		ClosedAt:    formatTime(issue.ClosedAt),
		Comments:    comments,
		Attachments: mcpAttachments(attachments),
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
	Status string `json:"status,omitempty" jsonschema:"open, in_progress, closed, active (open and in progress, the default) or all"`
	Query  string `json:"query,omitempty" jsonschema:"Only issues whose title or description contains this, ignoring case"`
}

type createIssueInput struct {
	Title       string `json:"title" jsonschema:"What the issue is about, at most 200 characters"`
	Description string `json:"description,omitempty" jsonschema:"More details, Discord markdown works"`
}

type updateIssueInput struct {
	ID          int64   `json:"id" jsonschema:"The issue's number"`
	Title       *string `json:"title,omitempty" jsonschema:"A new title, left as it is when not given"`
	Description *string `json:"description,omitempty" jsonschema:"A new description, left as it is when not given"`
	Status      *string `json:"status,omitempty" jsonschema:"open, in_progress or closed, left as it is when not given"`
}

type commentInput struct {
	ID      int64  `json:"id" jsonschema:"The issue's number"`
	Content string `json:"content" jsonschema:"The comment, Discord markdown works"`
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
	mcp.AddTool(server, &mcp.Tool{Name: "get_issue", Description: "Gets one issue with its description, attachments and comments.", Annotations: readOnly}, b.toolGetIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "create_issue", Description: "Creates an issue.", Annotations: changes}, b.toolCreateIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "update_issue", Description: "Changes an issue's title, description or status. Closing it means setting the status to closed.", Annotations: changes}, b.toolUpdateIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "comment_on_issue", Description: "Adds a comment to an issue.", Annotations: changes}, b.toolComment)
	mcp.AddTool(server, &mcp.Tool{Name: "delete_comment", Description: "Deletes a comment of an issue and its attachments for good.", Annotations: destructive}, b.toolDeleteComment)
	mcp.AddTool(server, &mcp.Tool{Name: "share_issue", Description: "Shares an issue with a link anyone can open without logging in, where they can read and comment on it, or turns the link off.", Annotations: changes}, b.toolShareIssue)
	mcp.AddTool(server, &mcp.Tool{Name: "delete_issue", Description: "Deletes an issue with its comments and attachments for good. Closing it keeps it around instead.", Annotations: destructive}, b.toolDeleteIssue)

	mcp.AddTool(server, &mcp.Tool{Name: "get_attachment", Description: "Gets a file of a note, issue or comment by its key. Images come back as images and text files as text.", Annotations: readOnly}, b.toolGetAttachment)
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
	var list []dbsqlc.Issue
	for _, issue := range all {
		if (status == "active" && issue.Status == issues.StatusClosed) || (status != "active" && status != "all" && issue.Status != status) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(issue.Title), query) && !strings.Contains(strings.ToLower(issue.Description), query) {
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
		outComments[i] = mcpComment{
			ID:          comment.ID,
			Content:     comment.Content,
			Author:      author,
			CreatedAt:   formatTime(comment.CreatedAt),
			Attachments: mcpAttachments(byComment[comment.ID]),
		}
	}
	return jsonResult(map[string]any{"issue": out, "comments": outComments})
}

func (b *Bot) toolGetIssue(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, any, error) {
	return b.getIssueResult(ctx, in.ID)
}

func (b *Bot) toolCreateIssue(ctx context.Context, _ *mcp.CallToolRequest, in createIssueInput) (*mcp.CallToolResult, any, error) {
	title, description, msg := issues.Validate(in.Title, in.Description)
	if msg != "" {
		return toolError("%s", msg)
	}
	issue, err := b.Database.CreateIssue(ctx, dbsqlc.CreateIssueParams{Title: title, Description: description, CreatedBy: int64(mcpUser(ctx))})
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
	if _, err = b.Database.UpdateIssue(ctx, dbsqlc.UpdateIssueParams{ID: in.ID, Title: title, Description: description, Status: status}); err != nil {
		return nil, nil, err
	}
	return b.getIssueResult(ctx, in.ID)
}

func (b *Bot) toolComment(ctx context.Context, _ *mcp.CallToolRequest, in commentInput) (*mcp.CallToolResult, any, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return toolError("A comment needs some text")
	}
	if len(content) > issues.MaxDescription {
		return toolError("The comment can be at most %d characters long", issues.MaxDescription)
	}
	if _, err := b.Database.CreateComment(ctx, dbsqlc.CreateCommentParams{IssueID: in.ID, Content: content, AuthorID: int64(mcpUser(ctx))}); err != nil {
		if isForeignKeyViolation(err) {
			return toolError("There is no issue #%d", in.ID)
		}
		return nil, nil, err
	}
	if err := b.Database.TouchIssue(ctx, in.ID); err != nil {
		return nil, nil, err
	}
	return b.getIssueResult(ctx, in.ID)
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
	isText := strings.HasPrefix(attachment.ContentType, "text/") || attachment.ContentType == "application/json"
	if !isImage && !isText {
		return toolError("%s can't be shown here, only images and text files can", info)
	}
	if isImage && attachment.Size > maxMCPImage {
		return toolError("%s is too big to show, images can be at most %d MB", info, maxMCPImage>>20)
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
	text := string(data)
	if attachment.Size > maxMCPText {
		text += fmt.Sprintf("\n\n[cut off after %d KB]", maxMCPText>>10)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: info + "\n\n" + text}}}, nil, nil
}
