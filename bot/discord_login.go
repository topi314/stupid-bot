package bot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/oauth2"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// The website logs in with Discord. Only the users in oauth.allowed_users get in. Logging in also reads the names and
// icons of your servers, which the bot can't look up itself since it isn't in them.

const (
	sessionCookie  = "stupid_session"
	redirectCookie = "stupid_login_redirect"
	sessionAge     = 30 * 24 * time.Hour
)

func (b *Bot) discordRedirectURL() string {
	return strings.TrimSuffix(b.Config.OAuth.PublicURL, "/") + "/api/discord/callback"
}

// authEnabled is whether the website needs a login. Without oauth set up, like when running it locally, it doesn't.
func (b *Bot) authEnabled() bool {
	return b.oauth != nil
}

// sessionKey signs the login cookies. It comes from the client secret, so logins survive restarts and end when the
// secret is reset.
func (b *Bot) sessionKey() []byte {
	mac := hmac.New(sha256.New, []byte(b.Config.OAuth.ClientSecret))
	mac.Write([]byte("stupid-bot session"))
	return mac.Sum(nil)
}

func (b *Bot) signSession(userID snowflake.ID, expires time.Time) string {
	payload := userID.String() + "." + strconv.FormatInt(expires.Unix(), 10)
	mac := hmac.New(sha256.New, b.sessionKey())
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// sessionUser returns who is logged in, if they still may use the website.
func (b *Bot) sessionUser(r *http.Request) (snowflake.ID, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return 0, false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 {
		return 0, false
	}
	mac := hmac.New(sha256.New, b.sessionKey())
	mac.Write([]byte(parts[0] + "." + parts[1]))
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return 0, false
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return 0, false
	}
	userID, err := snowflake.Parse(parts[0])
	if err != nil {
		return 0, false
	}
	// Checked on every request, so taking someone out of the config locks them out.
	return userID, slices.Contains(b.Config.OAuth.AllowedUsers, userID)
}

// publicPath is what works without logging in: the website's files, logging in, shared issues and the preview checks,
// which check logins themselves.
func publicPath(path string) bool {
	return !strings.HasPrefix(path, "/api/") ||
		path == "/api/health" ||
		path == "/api/me" ||
		strings.HasPrefix(path, "/api/discord/") ||
		strings.HasPrefix(path, "/api/preview/") ||
		strings.HasPrefix(path, "/api/shared/")
}

// requireLogin lets only allowed users use the API.
func (b *Bot) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !b.authEnabled() || publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if _, ok := b.sessionUser(r); !ok {
			writeError(w, http.StatusUnauthorized, "Log in with Discord to use this")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type meResponse struct {
	// Auth is whether the website needs a login at all.
	Auth      bool      `json:"auth"`
	LoggedIn  bool      `json:"logged_in"`
	ID        Snowflake `json:"id"`
	Name      string    `json:"name"`
	AvatarURL string    `json:"avatar_url"`
}

func (b *Bot) handleMe(w http.ResponseWriter, r *http.Request) {
	if !b.authEnabled() {
		writeJSON(w, http.StatusOK, meResponse{})
		return
	}
	userID, ok := b.sessionUser(r)
	if !ok {
		writeJSON(w, http.StatusOK, meResponse{Auth: true})
		return
	}
	name, _ := b.userName(r.Context(), userID)
	writeJSON(w, http.StatusOK, meResponse{Auth: true, LoggedIn: true, ID: Snowflake(userID), Name: name.Name, AvatarURL: name.AvatarURL})
}

// safeRedirect only allows paths on this website, so the login can't send anyone elsewhere.
func safeRedirect(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(path, "/\\") {
		return "/"
	}
	return path
}

func (b *Bot) handleDiscordLogin(w http.ResponseWriter, r *http.Request) {
	if b.oauth == nil {
		writeError(w, http.StatusNotFound, "Discord login isn't set up, see oauth in the config")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     redirectCookie,
		Value:    url.QueryEscape(safeRedirect(r.URL.Query().Get("rd"))),
		Path:     "/api/discord/",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   b.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, b.oauth.GenerateAuthorizationURL(oauth2.AuthorizationURLParams{
		RedirectURI: b.discordRedirectURL(),
		Scopes:      []discord.OAuth2Scope{discord.OAuth2ScopeIdentify, discord.OAuth2ScopeGuilds},
	}), http.StatusFound)
}

func (b *Bot) handleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	if b.oauth == nil {
		writeError(w, http.StatusNotFound, "Discord login isn't set up, see oauth in the config")
		return
	}
	redirect := "/"
	if cookie, err := r.Cookie(redirectCookie); err == nil {
		if value, err := url.QueryUnescape(cookie.Value); err == nil {
			redirect = safeRedirect(value)
		}
	}

	query := r.URL.Query()
	if query.Get("error") != "" {
		loginPage(w, http.StatusUnauthorized, "The Discord login was cancelled.", true)
		return
	}

	session, _, err := b.oauth.StartSession(query.Get("code"), query.Get("state"), rest.WithCtx(r.Context()))
	if err != nil {
		slog.WarnContext(r.Context(), "failed to finish discord login", tint.Err(err))
		loginPage(w, http.StatusUnauthorized, "The Discord login failed.", true)
		return
	}
	user, err := b.oauth.GetUser(session, rest.WithCtx(r.Context()))
	if err != nil {
		slog.WarnContext(r.Context(), "failed to get discord user", tint.Err(err))
		loginPage(w, http.StatusBadGateway, "Couldn't get your Discord account.", true)
		return
	}
	if !slices.Contains(b.Config.OAuth.AllowedUsers, user.ID) {
		slog.WarnContext(r.Context(), "someone not allowed tried to log in", slog.String("user_id", user.ID.String()), slog.String("username", user.Username))
		loginPage(w, http.StatusForbidden, fmt.Sprintf("Your Discord account %s (%s) isn't allowed here.", user.Username, user.ID), false)
		return
	}

	// Kept, so Refresh names can read the servers again without another login.
	if err = b.saveOAuthToken(r.Context(), user.ID, session); err != nil {
		slog.ErrorContext(r.Context(), "failed to save discord token", tint.Err(err))
	}
	if _, err = b.saveGuildNames(r.Context(), session.AccessToken); err != nil {
		// The login still works, the names stay as they were.
		slog.ErrorContext(r.Context(), "failed to save server names", tint.Err(err))
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    b.signSession(user.ID, time.Now().Add(sessionAge)),
		Path:     "/",
		MaxAge:   int(sessionAge.Seconds()),
		HttpOnly: true,
		Secure:   b.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{Name: redirectCookie, Path: "/api/discord/", MaxAge: -1})
	http.Redirect(w, r, redirect, http.StatusFound)
}

func (b *Bot) handleLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: b.secureCookies(), SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

// secureCookies keeps the cookies on HTTPS when the website is reached over it.
func (b *Bot) secureCookies() bool {
	return strings.HasPrefix(b.Config.OAuth.PublicURL, "https://")
}

// saveGuildNames saves the names and icons of the logged-in user's servers, and looks up all names again. It returns
// how many servers it saved.
func (b *Bot) saveGuildNames(ctx context.Context, accessToken string) (int, error) {
	guilds, err := b.userGuilds(ctx, accessToken)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, guild := range guilds {
		var iconURL string
		if icon := guild.IconURL(); icon != nil {
			iconURL = *icon
		}
		if err = b.Database.UpsertGuild(ctx, dbsqlc.UpsertGuildParams{ID: int64(guild.ID), Name: guild.Name, IconUrl: iconURL}); err != nil {
			return 0, err
		}
	}
	b.names.clear()
	slog.InfoContext(ctx, "saved server names from discord", slog.Int("servers", len(guilds)))
	return len(guilds), nil
}

func (b *Bot) saveOAuthToken(ctx context.Context, userID snowflake.ID, session oauth2.Session) error {
	scopes := make([]string, len(session.Scopes))
	for i, scope := range session.Scopes {
		scopes[i] = string(scope)
	}
	return b.Database.UpsertOAuthToken(ctx, dbsqlc.UpsertOAuthTokenParams{
		UserID:       int64(userID),
		AccessToken:  session.AccessToken,
		RefreshToken: session.RefreshToken,
		Scopes:       strings.Join(scopes, " "),
		TokenType:    string(session.TokenType),
		ExpiresAt:    pgtype.Timestamptz{Time: session.Expiration, Valid: true},
	})
}

// oauthSession is the Discord token kept from the user's last login, refreshed when it ran out.
func (b *Bot) oauthSession(ctx context.Context, userID snowflake.ID) (oauth2.Session, error) {
	token, err := b.Database.GetOAuthToken(ctx, int64(userID))
	if err != nil {
		return oauth2.Session{}, err
	}
	var scopes []discord.OAuth2Scope
	for _, scope := range strings.Fields(token.Scopes) {
		scopes = append(scopes, discord.OAuth2Scope(scope))
	}
	session := oauth2.Session{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		Scopes:       scopes,
		TokenType:    discord.TokenType(token.TokenType),
		Expiration:   token.ExpiresAt.Time,
	}
	// Refresh a little early, so it doesn't run out while it is used.
	if time.Now().Add(time.Minute).Before(session.Expiration) {
		return session, nil
	}
	if session, err = b.oauth.RefreshSession(session, rest.WithCtx(ctx)); err != nil {
		return oauth2.Session{}, fmt.Errorf("failed to refresh discord token: %w", err)
	}
	if err = b.saveOAuthToken(ctx, userID, session); err != nil {
		return oauth2.Session{}, err
	}
	return session, nil
}

// handleRefreshNames reads the names of your servers again with the Discord token from your login, and looks up all
// other names again too.
func (b *Bot) handleRefreshNames(w http.ResponseWriter, r *http.Request) {
	if !b.authEnabled() {
		writeError(w, http.StatusNotFound, "Discord login isn't set up, see oauth in the config")
		return
	}
	userID, ok := b.sessionUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "Log in with Discord to use this")
		return
	}
	session, err := b.oauthSession(r.Context(), userID)
	if err != nil {
		// Logged in before tokens were kept, or Discord took the token back: logging in again gets a new one.
		slog.WarnContext(r.Context(), "no discord token to refresh names with", tint.Err(err))
		writeError(w, http.StatusUnauthorized, "Log in with Discord again to refresh the names")
		return
	}
	servers, err := b.saveGuildNames(r.Context(), session.AccessToken)
	if err != nil {
		b.internalError(w, r, "failed to refresh server names", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"servers": servers})
}

// userGuilds lists all servers of the logged-in user. Discord answers with at most 200 at a time.
func (b *Bot) userGuilds(ctx context.Context, accessToken string) ([]discord.OAuth2Guild, error) {
	var (
		all   []discord.OAuth2Guild
		after snowflake.ID
	)
	for {
		page, err := b.Discord.Rest.GetCurrentUserGuilds(accessToken, 0, after, 200, 0, false, rest.WithCtx(ctx))
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < 200 {
			return all, nil
		}
		after = page[len(page)-1].ID
	}
}

// loginPage is a small page for when logging in doesn't work, since the website would just send them to log in again.
func loginPage(w http.ResponseWriter, status int, message string, retry bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	link := ""
	if retry {
		link = `<p><a href="/api/discord/login">Try again</a></p>`
	}
	_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>stupid-bot</title>
<body style="font-family:system-ui,sans-serif;background:#121212;color:#e4e4e7;display:grid;place-items:center;min-height:100vh;margin:0">
<main style="text-align:center"><h1 style="color:#5c5fea">stupid-bot</h1><p>%s</p>%s</main></body>`, html.EscapeString(message), link)
}
