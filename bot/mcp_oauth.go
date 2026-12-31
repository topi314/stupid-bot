package bot

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// The MCP server at /mcp is protected with OAuth, like the MCP spec asks for. The bot is its own authorization server:
// MCP clients like Claude find it through /.well-known, register themselves, and send you to /oauth/authorize. There you
// log in with Discord like on the website, and allow the client. It then gets short-lived access tokens and refresh
// tokens from /oauth/token. Only hashes of the tokens are stored.

const (
	mcpAccessTokenAge  = time.Hour
	mcpRefreshTokenAge = 90 * 24 * time.Hour
	mcpCodeAge         = 10 * time.Minute
)

// mcpCode is an authorization code, which a client trades for tokens once.
type mcpCode struct {
	clientID      string
	redirectURI   string
	codeChallenge string
	userID        snowflake.ID
	expires       time.Time
}

type mcpCodes struct {
	mu    sync.Mutex
	codes map[string]mcpCode
}

func newMCPCodes() *mcpCodes {
	return &mcpCodes{codes: map[string]mcpCode{}}
}

func (c *mcpCodes) add(code mcpCode) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for key, existing := range c.codes {
		if now.After(existing.expires) {
			delete(c.codes, key)
		}
	}
	key := rand.Text()
	c.codes[key] = code
	return key
}

// take returns a code and forgets it, so it only works once.
func (c *mcpCodes) take(key string) (mcpCode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	code, ok := c.codes[key]
	delete(c.codes, key)
	if !ok || time.Now().After(code.expires) {
		return mcpCode{}, false
	}
	return code, true
}

// publicBase is where the website is reachable, without a trailing slash.
func (b *Bot) publicBase() string {
	return strings.TrimSuffix(b.Config.OAuth.PublicURL, "/")
}

func (b *Bot) handleProtectedResourceMetadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, oauthex.ProtectedResourceMetadata{
		Resource:               b.publicBase() + "/mcp",
		AuthorizationServers:   []string{b.publicBase()},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "stupid-bot",
	})
}

func (b *Bot) handleAuthServerMetadata(w http.ResponseWriter, _ *http.Request) {
	base := b.publicBase()
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         base,
		"authorization_endpoint":                         base + "/oauth/authorize",
		"token_endpoint":                                 base + "/oauth/token",
		"registration_endpoint":                          base + "/oauth/register",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"authorization_response_iss_parameter_supported": true,
	})
}

// oauthError answers like RFC 6749 asks for, with {"error": ..., "error_description": ...}.
func oauthError(w http.ResponseWriter, status int, code string, description string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

// validRedirectURI allows HTTPS, and plain HTTP to the client's own machine, like Claude Code listening on localhost.
func validRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		host := u.Hostname()
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}
	return false
}

// handleRegister lets MCP clients register themselves (RFC 7591).
func (b *Bot) handleRegister(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "Invalid JSON")
		return
	}
	if len(request.RedirectURIs) == 0 || len(request.RedirectURIs) > 10 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "Give between 1 and 10 redirect_uris")
		return
	}
	for _, uri := range request.RedirectURIs {
		if !validRedirectURI(uri) {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", fmt.Sprintf("%q has to be https, or http to localhost", uri))
			return
		}
	}
	name := strings.TrimSpace(request.ClientName)
	if len(name) > 100 {
		name = name[:100]
	}

	client, err := b.Database.CreateOAuthClient(r.Context(), dbsqlc.CreateOAuthClientParams{
		ID:           rand.Text(),
		Name:         name,
		RedirectUris: request.RedirectURIs,
	})
	if err != nil {
		b.internalError(w, r, "failed to register oauth client", err)
		return
	}
	slog.InfoContext(r.Context(), "an mcp client registered", slog.String("client_id", client.ID), slog.String("name", client.Name))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  client.ID,
		"client_id_issued_at":        client.CreatedAt.Time.Unix(),
		"client_name":                client.Name,
		"redirect_uris":              client.RedirectUris,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// authorizeRequest is what a client asks for at /oauth/authorize.
type authorizeRequest struct {
	ClientID      string
	RedirectURI   string
	State         string
	CodeChallenge string
}

// checkAuthorize validates an authorization request. Until the client and its redirect URI are known good, problems are
// shown on a page instead of sent to the redirect URI, which could be anyone's.
func (b *Bot) checkAuthorize(w http.ResponseWriter, r *http.Request, values url.Values) (authorizeRequest, dbsqlc.OauthClient, bool) {
	request := authorizeRequest{
		ClientID:      values.Get("client_id"),
		RedirectURI:   values.Get("redirect_uri"),
		State:         values.Get("state"),
		CodeChallenge: values.Get("code_challenge"),
	}
	client, err := b.Database.GetOAuthClient(r.Context(), request.ClientID)
	if err != nil {
		loginPage(w, http.StatusBadRequest, "This app isn't known. Remove it and connect it again.", false)
		return request, client, false
	}
	if request.RedirectURI == "" && len(client.RedirectUris) == 1 {
		request.RedirectURI = client.RedirectUris[0]
	}
	if !slices.Contains(client.RedirectUris, request.RedirectURI) {
		loginPage(w, http.StatusBadRequest, "This app asked to go back somewhere it didn't register.", false)
		return request, client, false
	}
	if values.Get("response_type") != "code" {
		redirectWithError(w, r, request, "unsupported_response_type", "Only response_type=code works")
		return request, client, false
	}
	if request.CodeChallenge == "" || values.Get("code_challenge_method") != "S256" {
		redirectWithError(w, r, request, "invalid_request", "PKCE with S256 is required")
		return request, client, false
	}
	return request, client, true
}

func redirectWithError(w http.ResponseWriter, r *http.Request, request authorizeRequest, code string, description string) {
	values := url.Values{"error": {code}, "error_description": {description}}
	if request.State != "" {
		values.Set("state", request.State)
	}
	http.Redirect(w, r, appendQuery(request.RedirectURI, values), http.StatusFound)
}

func appendQuery(raw string, values url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	query := u.Query()
	for key, vals := range values {
		for _, val := range vals {
			query.Add(key, val)
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

// handleAuthorize shows the page where you allow an MCP client, after logging in with Discord.
func (b *Bot) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	if !b.authEnabled() {
		loginPage(w, http.StatusNotFound, "The MCP server needs the Discord login, see oauth in the config.", false)
		return
	}
	request, client, ok := b.checkAuthorize(w, r, r.URL.Query())
	if !ok {
		return
	}
	if _, ok = b.sessionUser(r); !ok {
		// Log in like on the website, and come back here.
		http.Redirect(w, r, "/api/discord/login?rd="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}

	name := client.Name
	if name == "" {
		name = "An app"
	}
	redirect, _ := url.Parse(request.RedirectURI)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Allow %[1]s · stupid-bot</title>
<body style="font-family:system-ui,sans-serif;background:#121212;color:#e4e4e7;display:grid;place-items:center;min-height:100vh;margin:0">
<main style="max-width:28rem;padding:1.5rem;border:1px solid #2a2a2a;border-radius:.75rem;background:#181818">
<h1 style="color:#5c5fea;margin-top:0">stupid-bot</h1>
<p><strong>%[1]s</strong> wants to use stupid-bot's MCP server for you: read and change your notes and issues, and read the bot's status and counters.</p>
<p style="color:#a1a1aa;font-size:.85rem">It goes back to %[2]s afterwards. You can only take its access back by removing it there for now.</p>
<form method="post" action="/oauth/authorize" style="display:flex;gap:.5rem;justify-content:flex-end">
<input type="hidden" name="client_id" value="%[3]s"><input type="hidden" name="redirect_uri" value="%[4]s">
<input type="hidden" name="state" value="%[5]s"><input type="hidden" name="code_challenge" value="%[6]s">
<input type="hidden" name="code_challenge_method" value="S256"><input type="hidden" name="response_type" value="code">
<button name="decision" value="deny" style="padding:.5rem 1rem;border-radius:.5rem;border:1px solid #3f3f46;background:transparent;color:#e4e4e7;cursor:pointer">Deny</button>
<button name="decision" value="allow" style="padding:.5rem 1rem;border-radius:.5rem;border:0;background:#5c5fea;color:white;cursor:pointer">Allow</button>
</form></main></body>`,
		html.EscapeString(name),
		html.EscapeString(redirect.Host),
		html.EscapeString(request.ClientID),
		html.EscapeString(request.RedirectURI),
		html.EscapeString(request.State),
		html.EscapeString(request.CodeChallenge),
	)
}

// handleAuthorizeDecision gets the answer to the page above. sameOrigin makes sure it came from that page.
func (b *Bot) handleAuthorizeDecision(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		loginPage(w, http.StatusBadRequest, "Invalid form.", false)
		return
	}
	request, client, ok := b.checkAuthorize(w, r, r.PostForm)
	if !ok {
		return
	}
	userID, ok := b.sessionUser(r)
	if !ok {
		loginPage(w, http.StatusUnauthorized, "Your login ran out. Connect the app again.", false)
		return
	}
	if r.PostForm.Get("decision") != "allow" {
		redirectWithError(w, r, request, "access_denied", "You didn't allow it")
		return
	}

	code := b.mcpCodes.add(mcpCode{
		clientID:      client.ID,
		redirectURI:   request.RedirectURI,
		codeChallenge: request.CodeChallenge,
		userID:        userID,
		expires:       time.Now().Add(mcpCodeAge),
	})
	slog.InfoContext(r.Context(), "allowed an mcp client", slog.String("client_id", client.ID), slog.String("name", client.Name))
	values := url.Values{"code": {code}, "iss": {b.publicBase()}}
	if request.State != "" {
		values.Set("state", request.State)
	}
	http.Redirect(w, r, appendQuery(request.RedirectURI, values), http.StatusFound)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// issueTokens creates an access token and a refresh token for a client.
func (b *Bot) issueTokens(w http.ResponseWriter, r *http.Request, clientID string, userID snowflake.ID) {
	access, refresh := rand.Text()+rand.Text(), rand.Text()+rand.Text()
	now := time.Now()
	for _, token := range []struct {
		value, kind string
		age         time.Duration
	}{{access, "access", mcpAccessTokenAge}, {refresh, "refresh", mcpRefreshTokenAge}} {
		if err := b.Database.CreateMCPToken(r.Context(), dbsqlc.CreateMCPTokenParams{
			Hash:      hashToken(token.value),
			Kind:      token.kind,
			ClientID:  clientID,
			UserID:    int64(userID),
			ExpiresAt: pgtype.Timestamptz{Time: now.Add(token.age), Valid: true},
		}); err != nil {
			b.internalError(w, r, "failed to save mcp token", err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(mcpAccessTokenAge.Seconds()),
		"refresh_token": refresh,
	})
}

// handleToken trades an authorization code or a refresh token for new tokens.
func (b *Bot) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "Invalid form")
		return
	}
	form := r.PostForm
	clientID := form.Get("client_id")

	switch form.Get("grant_type") {
	case "authorization_code":
		code, ok := b.mcpCodes.take(form.Get("code"))
		if !ok || code.clientID != clientID || code.redirectURI != form.Get("redirect_uri") {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "The code is wrong, used or ran out")
			return
		}
		// PKCE: the verifier has to hash to the challenge the client started with.
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(code.codeChallenge)) != 1 {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "The code_verifier doesn't fit the code_challenge")
			return
		}
		if !slices.Contains(b.Config.OAuth.AllowedUsers, code.userID) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "You aren't allowed to use stupid-bot anymore")
			return
		}
		b.issueTokens(w, r, clientID, code.userID)

	case "refresh_token":
		hash := hashToken(form.Get("refresh_token"))
		token, err := b.Database.GetMCPToken(r.Context(), dbsqlc.GetMCPTokenParams{Hash: hash, Kind: "refresh"})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && clientID != "" && token.ClientID != clientID) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "The refresh token is wrong or ran out")
			return
		}
		if err != nil {
			b.internalError(w, r, "failed to get refresh token", err)
			return
		}
		userID := snowflake.ID(token.UserID)
		if !slices.Contains(b.Config.OAuth.AllowedUsers, userID) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "You aren't allowed to use stupid-bot anymore")
			return
		}
		// Refresh tokens are used once, the client gets a new one.
		if err = b.Database.DeleteMCPToken(r.Context(), hash); err != nil {
			b.internalError(w, r, "failed to delete refresh token", err)
			return
		}
		b.issueTokens(w, r, token.ClientID, userID)

	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "Use authorization_code or refresh_token")
	}
}

// verifyMCPToken checks the access token of a request to /mcp.
func (b *Bot) verifyMCPToken(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	row, err := b.Database.GetMCPToken(ctx, dbsqlc.GetMCPTokenParams{Hash: hashToken(token), Kind: "access"})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	userID := snowflake.ID(row.UserID)
	// Checked on every request, so taking someone out of the config locks them out here too.
	if !slices.Contains(b.Config.OAuth.AllowedUsers, userID) {
		return nil, auth.ErrInvalidToken
	}
	// The client's name, like "Claude Code", is who comments and the notifications say did it.
	var agent string
	if client, err := b.Database.GetOAuthClient(ctx, row.ClientID); err == nil {
		agent = client.Name
	}
	return &auth.TokenInfo{Expiration: row.ExpiresAt.Time, UserID: userID.String(), Extra: map[string]any{mcpAgentKey: agent}}, nil
}

// cleanMCPTokens deletes tokens that ran out, now and then.
func (b *Bot) cleanMCPTokens(ctx context.Context) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		if err := b.Database.DeleteExpiredMCPTokens(ctx); err != nil {
			slog.WarnContext(ctx, "failed to delete expired mcp tokens", tint.Err(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
