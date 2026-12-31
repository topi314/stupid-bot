package bot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// Preview shares let people without a login into a preview, see preview.go. Each has its own random code, so a
// preview's link doesn't open anything else, like the share page of its issue, and the other way round.

const maxPreviewShareName = 200

type previewShareResponse struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
	// Link is what to give people: the preview's link with the share's code.
	Link      string     `json:"link"`
	Name      string     `json:"name"`
	IssueID   *int64     `json:"issue_id"`
	CreatedBy Snowflake  `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	Expired   bool       `json:"expired"`
}

// previewShareLink is the share's preview link with its code, which lets anyone in.
func previewShareLink(share dbsqlc.PreviewShare) string {
	u, err := url.Parse(share.URL)
	if err != nil {
		return share.URL
	}
	query := u.Query()
	query.Set(previewParam, share.Code)
	u.RawQuery = query.Encode()
	return u.String()
}

func newPreviewShareResponse(share dbsqlc.PreviewShare) previewShareResponse {
	response := previewShareResponse{
		ID:        share.ID,
		URL:       share.URL,
		Link:      previewShareLink(share),
		Name:      share.Name,
		IssueID:   share.IssueID,
		CreatedBy: Snowflake(share.CreatedBy),
		CreatedAt: share.CreatedAt.Time,
	}
	if share.ExpiresAt.Valid {
		response.ExpiresAt = &share.ExpiresAt.Time
		response.Expired = share.ExpiresAt.Time.Before(time.Now())
	}
	return response
}

// issuePreviewShares are the newest working share of each issue, by issue.
func (b *Bot) issuePreviewShares(ctx context.Context, ids []int64) (map[int64]dbsqlc.PreviewShare, error) {
	shares, err := b.Database.ListIssuePreviewShares(ctx, ids)
	if err != nil {
		return nil, err
	}
	byIssue := map[int64]dbsqlc.PreviewShare{}
	for _, share := range shares {
		if _, ok := byIssue[*share.IssueID]; !ok {
			byIssue[*share.IssueID] = share
		}
	}
	return byIssue, nil
}

type previewShareRequest struct {
	// URL is the preview, the issue's preview when left out and IssueID is given.
	URL     string `json:"url"`
	Name    string `json:"name"`
	IssueID *int64 `json:"issue_id"`
	// ExpiresInHours is how long the link works, for good when 0.
	ExpiresInHours int `json:"expires_in_hours"`
}

// createPreviewShare makes a share with a new code. msg says what is wrong with the request.
func (b *Bot) createPreviewShare(ctx context.Context, in previewShareRequest, by int64) (dbsqlc.PreviewShare, string, error) {
	if !b.previewsEnabled() {
		return dbsqlc.PreviewShare{}, "Previews aren't set up, see preview in the config", nil
	}
	in.URL = strings.TrimSpace(in.URL)
	in.Name = strings.TrimSpace(in.Name)
	if in.IssueID != nil {
		issue, err := b.Database.GetIssue(ctx, *in.IssueID)
		if errors.Is(err, pgx.ErrNoRows) {
			return dbsqlc.PreviewShare{}, "That issue doesn't exist", nil
		}
		if err != nil {
			return dbsqlc.PreviewShare{}, "", err
		}
		if in.URL == "" && issue.PreviewURL != nil {
			in.URL = *issue.PreviewURL
		}
	}
	if in.URL == "" {
		return dbsqlc.PreviewShare{}, "Give the preview's link", nil
	}
	host := b.previewHost(in.URL)
	if host == "" {
		return dbsqlc.PreviewShare{}, "Only previews under " + strings.Join(b.Config.Preview.Domains, " or ") + " can be shared", nil
	}
	if len(in.Name) > maxPreviewShareName {
		return dbsqlc.PreviewShare{}, "The name can be at most 200 characters long", nil
	}
	if in.ExpiresInHours < 0 || in.ExpiresInHours > 24*365 {
		return dbsqlc.PreviewShare{}, "expires_in_hours has to be between 0 (for good) and 8760", nil
	}
	var expires pgtype.Timestamptz
	if in.ExpiresInHours > 0 {
		expires = pgtype.Timestamptz{Time: time.Now().Add(time.Duration(in.ExpiresInHours) * time.Hour), Valid: true}
	}
	share, err := b.Database.CreatePreviewShare(ctx, dbsqlc.CreatePreviewShareParams{
		Code:      rand.Text(),
		URL:       in.URL,
		Host:      host,
		Name:      in.Name,
		IssueID:   in.IssueID,
		CreatedBy: by,
		ExpiresAt: expires,
	})
	return share, "", err
}

func (b *Bot) handlePreviewShares(w http.ResponseWriter, r *http.Request) {
	shares, err := b.Database.ListPreviewShares(r.Context())
	if err != nil {
		b.internalError(w, r, "failed to list preview shares", err)
		return
	}
	response := make([]previewShareResponse, len(shares))
	for i, share := range shares {
		response[i] = newPreviewShareResponse(share)
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": response, "domains": b.Config.Preview.Domains})
}

func (b *Bot) handleCreatePreviewShare(w http.ResponseWriter, r *http.Request) {
	var in previewShareRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request")
		return
	}
	userID, _ := b.sessionUser(r)
	share, msg, err := b.createPreviewShare(r.Context(), in, int64(userID))
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err != nil {
		b.internalError(w, r, "failed to create preview share", err)
		return
	}
	writeJSON(w, http.StatusCreated, newPreviewShareResponse(share))
}

func (b *Bot) handleDeletePreviewShare(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "share")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid share ID")
		return
	}
	deleted, err := b.Database.DeletePreviewShare(r.Context(), id)
	if err != nil {
		b.internalError(w, r, "failed to delete preview share", err)
		return
	}
	if deleted == 0 {
		writeError(w, http.StatusNotFound, "That share doesn't exist anymore")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// The MCP tools for preview shares.

type sharePreviewInput struct {
	URL            string `json:"url,omitempty" jsonschema:"The preview's link, like https://name.stupid.topi.lol. The issue's preview when left out and issue_id is given"`
	IssueID        int64  `json:"issue_id,omitempty" jsonschema:"The issue the preview is for, when there is one. Its share page then links to the preview"`
	Name           string `json:"name,omitempty" jsonschema:"What or who the share is for, so it can be found again"`
	ExpiresInHours int    `json:"expires_in_hours,omitempty" jsonschema:"How long the link works, for good when left out"`
}

type unsharePreviewInput struct {
	ID int64 `json:"id" jsonschema:"The share's ID, from list_preview_shares or share_preview"`
}

func (b *Bot) toolSharePreview(ctx context.Context, _ *mcp.CallToolRequest, in sharePreviewInput) (*mcp.CallToolResult, any, error) {
	request := previewShareRequest{URL: in.URL, Name: in.Name, ExpiresInHours: in.ExpiresInHours}
	if in.IssueID > 0 {
		request.IssueID = &in.IssueID
	}
	share, msg, err := b.createPreviewShare(ctx, request, int64(mcpUser(ctx)))
	if msg != "" {
		return toolError("%s", msg)
	}
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(newPreviewShareResponse(share))
}

func (b *Bot) toolListPreviewShares(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	shares, err := b.Database.ListPreviewShares(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make([]previewShareResponse, len(shares))
	for i, share := range shares {
		out[i] = newPreviewShareResponse(share)
	}
	return jsonResult(map[string]any{"shares": out, "count": len(out)})
}

func (b *Bot) toolUnsharePreview(ctx context.Context, _ *mcp.CallToolRequest, in unsharePreviewInput) (*mcp.CallToolResult, any, error) {
	deleted, err := b.Database.DeletePreviewShare(ctx, in.ID)
	if err != nil {
		return nil, nil, err
	}
	if deleted == 0 {
		return toolError("There is no preview share %d", in.ID)
	}
	return jsonResult(map[string]any{"deleted": true, "id": in.ID})
}
