package bot

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// Previews are dev servers agents make reachable under preview.domains, like https://mindless-spider.stupid.topi.lol,
// so the work on an issue can be tried out. The proxy in front of them asks /api/preview/auth whether a request may go
// through (Traefik's forwardAuth), and stupid-bot lets in:
//
//   - the allowed users, who log in on the website: /api/preview/login sends them back to the preview with a short
//     lived token for it.
//   - anyone with a preview share's link: the preview link with ?stupid_preview=<the share's code>. Preview shares are
//     made on the website or through MCP, for an issue or not, see preview_shares.go.
//
// Either is traded for a cookie that only works for that one preview, so the dev servers never see the website's login
// cookie. Deleting a share, or it running out, ends what its link let in.

type PreviewConfig struct {
	// Domains are where previews are, like stupid.topi.lol for https://<name>.stupid.topi.lol. Previews need the Discord
	// login (oauth) and are off while this is empty.
	Domains []string `toml:"domains"`
}

func (c PreviewConfig) String() string {
	return fmt.Sprintf("\n   Domains: %v", c.Domains)
}

const (
	previewParam  = "stupid_preview"
	previewCookie = "stupid_preview"
	// previewLoginTTL is how long the token in the link after logging in works, just long enough for the redirect.
	previewLoginTTL  = 2 * time.Minute
	previewCookieTTL = 30 * 24 * time.Hour
)

// The kinds of signed preview tokens. They are signed for one host, so a token for one preview doesn't open another.
const (
	// previewLogin is the token in the link after logging in, for a user.
	previewLogin = "l"
	// previewUser is the cookie of a user who logged in.
	previewUser = "u"
	// previewShare is the cookie of someone with a preview share's link, signed with the share's code too.
	previewShare = "s"
)

func (b *Bot) previewsEnabled() bool {
	return b.Config.OAuth.Enabled() && len(b.Config.Preview.Domains) > 0
}

// previewHost is the host of a preview link, empty when it isn't under preview.domains.
func (b *Bot) previewHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return b.previewDomainHost(u.Host)
}

// previewDomainHost is host without its port and in lowercase, empty when it isn't under preview.domains.
func (b *Bot) previewDomainHost(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, domain := range b.Config.Preview.Domains {
		domain = strings.ToLower(strings.Trim(domain, "."))
		if name, ok := strings.CutSuffix(host, "."+domain); ok && name != "" {
			return host
		}
	}
	return ""
}

func (b *Bot) previewKey() []byte {
	mac := hmac.New(sha256.New, []byte(b.Config.OAuth.ClientSecret))
	mac.Write([]byte("stupid-bot preview"))
	return mac.Sum(nil)
}

func (b *Bot) previewMAC(kind string, host string, subject string, expires string, shareCode string) []byte {
	mac := hmac.New(sha256.New, b.previewKey())
	mac.Write([]byte(strings.Join([]string{kind, host, subject, expires, shareCode}, "\x00")))
	return mac.Sum(nil)
}

// signPreview makes a token of the kind for the host, like "u.<user id>.<expiry>.<signature>".
func (b *Bot) signPreview(kind string, host string, subject string, expires time.Time, shareCode string) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	return kind + "." + subject + "." + exp + "." + base64.RawURLEncoding.EncodeToString(b.previewMAC(kind, host, subject, exp, shareCode))
}

// parsePreview splits a token of the kind that hasn't run out into its subject, signature and expiry, for checking.
func (b *Bot) parsePreview(token string, kind string) (subject string, sig []byte, exp string, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != kind {
		return "", nil, "", false
	}
	expires, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return "", nil, "", false
	}
	sig, err = base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return "", nil, "", false
	}
	return parts[1], sig, parts[2], true
}

// allowedPreviewUser checks a login token or cookie of a user, who has to still be allowed.
func (b *Bot) allowedPreviewUser(token string, kind string, host string) bool {
	subject, sig, exp, ok := b.parsePreview(token, kind)
	if !ok || !hmac.Equal(sig, b.previewMAC(kind, host, subject, exp, "")) {
		return false
	}
	userID, err := snowflake.Parse(subject)
	return err == nil && slices.Contains(b.Config.OAuth.AllowedUsers, userID)
}

// activeShare reports whether the share still works and is for the host.
func activeShare(share dbsqlc.PreviewShare, host string) bool {
	return share.Host == host && (!share.ExpiresAt.Valid || share.ExpiresAt.Time.After(time.Now()))
}

// previewShareCookie checks the cookie of someone with a share's link: the share has to still be there, work and be
// for this preview.
func (b *Bot) previewShareCookie(r *http.Request, token string, host string) (bool, error) {
	subject, sig, exp, ok := b.parsePreview(token, previewShare)
	if !ok {
		return false, nil
	}
	id, err := strconv.ParseInt(subject, 10, 64)
	if err != nil {
		return false, nil
	}
	share, err := b.Database.GetPreviewShare(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return activeShare(share, host) && hmac.Equal(sig, b.previewMAC(previewShare, host, subject, exp, share.Code)), nil
}

// handlePreviewAuth answers the proxy's forwardAuth requests for previews: 200 lets the request through, anything
// else is sent to the visitor instead.
func (b *Bot) handlePreviewAuth(w http.ResponseWriter, r *http.Request) {
	host := b.previewDomainHost(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		writeError(w, http.StatusForbidden, "Not a preview")
		return
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto != "http" {
		proto = "https"
	}
	uri := r.Header.Get("X-Forwarded-Uri")
	if !strings.HasPrefix(uri, "/") {
		uri = "/" + uri
	}
	target, err := url.Parse(proto + "://" + host + uri)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid preview link")
		return
	}

	// A token in the link is traded for a cookie, and the link is opened again without it.
	if query := target.Query(); query.Has(previewParam) {
		token := query.Get(previewParam)
		query.Del(previewParam)
		target.RawQuery = query.Encode()

		var cookie string
		if b.allowedPreviewUser(token, previewLogin, host) {
			subject, _, _, _ := b.parsePreview(token, previewLogin)
			cookie = b.signPreview(previewUser, host, subject, time.Now().Add(previewCookieTTL), "")
		} else if !strings.Contains(token, ".") {
			// Share codes have no dots, the signed tokens do.
			share, err := b.Database.GetPreviewShareByCode(r.Context(), token)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				b.internalError(w, r, "failed to check preview share link", err)
				return
			}
			if err == nil && activeShare(share, host) {
				expires := time.Now().Add(previewCookieTTL)
				if share.ExpiresAt.Valid && share.ExpiresAt.Time.Before(expires) {
					expires = share.ExpiresAt.Time
				}
				cookie = b.signPreview(previewShare, host, strconv.FormatInt(share.ID, 10), expires, share.Code)
			}
		}
		if cookie != "" {
			http.SetCookie(w, &http.Cookie{
				Name:     previewCookie,
				Value:    cookie,
				Path:     "/",
				MaxAge:   int(previewCookieTTL.Seconds()),
				HttpOnly: true,
				Secure:   proto == "https",
				SameSite: http.SameSiteLaxMode,
			})
			http.Redirect(w, r, target.String(), http.StatusFound)
			return
		}
	}

	if cookie, err := r.Cookie(previewCookie); err == nil {
		if b.allowedPreviewUser(cookie.Value, previewUser, host) {
			w.WriteHeader(http.StatusOK)
			return
		}
		ok, err := b.previewShareCookie(r, cookie.Value, host)
		if err != nil {
			b.internalError(w, r, "failed to check preview cookie", err)
			return
		}
		if ok {
			w.WriteHeader(http.StatusOK)
			return
		}
	}

	// Pages go to the login, everything else just isn't allowed.
	method := r.Header.Get("X-Forwarded-Method")
	if method != "" && method != http.MethodGet && method != http.MethodHead {
		writeError(w, http.StatusUnauthorized, "Open the preview's link to log in first")
		return
	}
	login := strings.TrimSuffix(b.Config.OAuth.PublicURL, "/") + "/api/preview/login?rd=" + url.QueryEscape(target.String())
	http.Redirect(w, r, login, http.StatusFound)
}

// handlePreviewLogin sends someone who is logged in on the website back to the preview in rd with a token for it, and
// someone who isn't to the Discord login first.
func (b *Bot) handlePreviewLogin(w http.ResponseWriter, r *http.Request) {
	rd := r.URL.Query().Get("rd")
	host := b.previewHost(rd)
	if host == "" {
		writeError(w, http.StatusBadRequest, "That isn't a preview link")
		return
	}
	userID, ok := b.sessionUser(r)
	if !ok {
		http.Redirect(w, r, "/api/discord/login?rd="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	target, _ := url.Parse(rd)
	query := target.Query()
	query.Set(previewParam, b.signPreview(previewLogin, host, userID.String(), time.Now().Add(previewLoginTTL), ""))
	target.RawQuery = query.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}
