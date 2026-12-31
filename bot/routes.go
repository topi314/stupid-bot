package bot

import (
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/topi314/stupid-bot/frontend"
)

// The website has no login of its own, it is meant to sit behind a proxy which handles that (like Authelia).
func (b *Bot) routes() (http.Handler, error) {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", b.handleHealth)
	mux.HandleFunc("GET /api/overview", b.handleOverview)
	mux.HandleFunc("GET /api/notes", b.handleNotes)
	mux.HandleFunc("POST /api/notes", b.handleCreateNote)
	mux.HandleFunc("PATCH /api/notes/{note}", b.handleUpdateNote)
	mux.HandleFunc("DELETE /api/notes/{note}", b.handleDeleteNote)
	mux.HandleFunc("GET /api/me", b.handleMe)

	// The MCP server and the OAuth server that logs in to it, see mcp.go and mcp_oauth.go.
	if b.authEnabled() {
		mux.HandleFunc("GET /.well-known/oauth-protected-resource", b.handleProtectedResourceMetadata)
		mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", b.handleProtectedResourceMetadata)
		mux.HandleFunc("GET /.well-known/oauth-authorization-server", b.handleAuthServerMetadata)
		mux.HandleFunc("POST /oauth/register", b.handleRegister)
		mux.HandleFunc("GET /oauth/authorize", b.handleAuthorize)
		mux.HandleFunc("POST /oauth/authorize", b.handleAuthorizeDecision)
		mux.HandleFunc("POST /oauth/token", b.handleToken)
		mux.Handle("/mcp", b.mcpHandler())
	}
	// The proxy in front of the previews asks whether requests may go through, see preview.go.
	if b.previewsEnabled() {
		mux.HandleFunc("/api/preview/auth", b.handlePreviewAuth)
		mux.HandleFunc("GET /api/preview/login", b.handlePreviewLogin)
		mux.HandleFunc("GET /api/preview-shares", b.handlePreviewShares)
		mux.HandleFunc("POST /api/preview-shares", b.handleCreatePreviewShare)
		mux.HandleFunc("DELETE /api/preview-shares/{share}", b.handleDeletePreviewShare)
	}
	mux.HandleFunc("GET /api/discord/login", b.handleDiscordLogin)
	mux.HandleFunc("GET /api/discord/callback", b.handleDiscordCallback)
	mux.HandleFunc("POST /api/discord/logout", b.handleLogout)
	mux.HandleFunc("POST /api/names/refresh", b.handleRefreshNames)
	mux.HandleFunc("PUT /api/issues/{issue}/share", b.handleShareIssue)
	mux.HandleFunc("DELETE /api/issues/{issue}/share", b.handleUnshareIssue)
	mux.HandleFunc("GET /api/shared/issues/{code}", b.handleSharedIssue)
	mux.HandleFunc("POST /api/shared/issues/{code}/comments", b.handleCreateSharedComment)
	mux.HandleFunc("GET /api/shared/issues/{code}/attachments/{attachment}", b.handleSharedAttachment)
	mux.HandleFunc("GET /api/attachments/{attachment}", b.handleAttachment)
	mux.HandleFunc("GET /api/issues", b.handleIssues)
	mux.HandleFunc("GET /api/issues/{issue}", b.handleIssue)
	mux.HandleFunc("POST /api/issues/{issue}/attachments", b.handleIssueUpload)
	mux.HandleFunc("GET /api/issues/{issue}/comments", b.handleComments)
	mux.HandleFunc("POST /api/issues/{issue}/comments", b.handleCreateComment)
	mux.HandleFunc("DELETE /api/issues/{issue}/comments/{comment}", b.handleDeleteComment)
	mux.HandleFunc("POST /api/issues", b.handleCreateIssue)
	mux.HandleFunc("POST /api/issues/{issue}/touch-up", b.handleTouchUpIssue)
	mux.HandleFunc("POST /api/issues/{issue}/restore-description", b.handleRestoreIssueDescription)
	mux.HandleFunc("GET /api/projects", b.handleProjects)
	mux.HandleFunc("PATCH /api/issues/{issue}", b.handleUpdateIssue)
	mux.HandleFunc("DELETE /api/issues/{issue}", b.handleDeleteIssue)

	// Unknown API paths are errors, not the website.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "Not found")
	})

	spa, err := frontend.Handler()
	if err != nil {
		return nil, err
	}
	if dist, err := frontend.Dist(); err == nil {
		if _, err = fs.Stat(dist, "index.html"); err != nil {
			slog.Warn("the website isn't built into this binary, run npm run embed in frontend first")
		}
	}
	mux.Handle("/", spa)

	return securityHeaders(sameOrigin(b.requireLogin(gzipJSON(mux)))), nil
}

func (b *Bot) internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	slog.ErrorContext(r.Context(), msg, slog.Any("err", err))
	writeError(w, http.StatusInternalServerError, "Something went wrong, please try again")
}
