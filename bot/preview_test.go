package bot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/snowflake/v2"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/topi314/stupid-bot/internal/db"
	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

const previewTestUser = snowflake.ID(170939974227591168)

func previewTestBot() *Bot {
	cfg := DefaultConfig()
	cfg.OAuth = OAuthConfig{ClientSecret: "secret", PublicURL: "https://stupid.example", AllowedUsers: []snowflake.ID{previewTestUser}}
	cfg.Preview.Domains = []string{"stupid.example"}
	return &Bot{Config: cfg}
}

// previewAuth asks like Traefik's forwardAuth does for a request to rawURL.
func previewAuth(b *Bot, method string, rawURL string, cookie string) *httptest.ResponseRecorder {
	u, _ := url.Parse(rawURL)
	r := httptest.NewRequest(http.MethodGet, "http://stupid-bot:8080/api/preview/auth", nil)
	r.Header.Set("X-Forwarded-Method", method)
	r.Header.Set("X-Forwarded-Proto", u.Scheme)
	r.Header.Set("X-Forwarded-Host", u.Host)
	r.Header.Set("X-Forwarded-Uri", u.RequestURI())
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: previewCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	b.handlePreviewAuth(w, r)
	return w
}

func previewCookieOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == previewCookie {
			if !c.HttpOnly || !c.Secure || c.Domain != "" {
				t.Fatalf("the preview cookie has to be HttpOnly, Secure and only for its host: %+v", c)
			}
			return c.Value
		}
	}
	t.Fatalf("no preview cookie in %v", w.Header())
	return ""
}

func TestPreviewLogin(t *testing.T) {
	b := previewTestBot()
	page := "https://spider.stupid.example/app?tab=2"

	if w := previewAuth(b, "GET", "https://stupid.example.evil.com/", ""); w.Code != http.StatusForbidden {
		t.Fatalf("a host outside preview.domains: %d", w.Code)
	}
	if w := previewAuth(b, "POST", page, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("a POST without a cookie: %d", w.Code)
	}
	w := previewAuth(b, "GET", page, "")
	want := "https://stupid.example/api/preview/login?rd=" + url.QueryEscape(page)
	if w.Code != http.StatusFound || w.Header().Get("Location") != want {
		t.Fatalf("a page without a cookie goes to the login: %d %s", w.Code, w.Header().Get("Location"))
	}

	// Not logged in on the website: the Discord login comes first and comes back here.
	login := httptest.NewRequest(http.MethodGet, "/api/preview/login?rd="+url.QueryEscape(page), nil)
	lw := httptest.NewRecorder()
	b.handlePreviewLogin(lw, login)
	if loc := lw.Header().Get("Location"); lw.Code != http.StatusFound || loc != "/api/discord/login?rd="+url.QueryEscape(login.URL.RequestURI()) {
		t.Fatalf("not logged in: %d %s", lw.Code, loc)
	}
	// Previews only: the login doesn't send anyone elsewhere.
	bad := httptest.NewRequest(http.MethodGet, "/api/preview/login?rd="+url.QueryEscape("https://evil.com/"), nil)
	bw := httptest.NewRecorder()
	b.handlePreviewLogin(bw, bad)
	if bw.Code != http.StatusBadRequest {
		t.Fatalf("login to a host that isn't a preview: %d", bw.Code)
	}

	// Logged in: back to the preview with a token, which is traded for a cookie.
	login.AddCookie(&http.Cookie{Name: sessionCookie, Value: b.signSession(previewTestUser, time.Now().Add(time.Hour))})
	lw = httptest.NewRecorder()
	b.handlePreviewLogin(lw, login)
	back := lw.Header().Get("Location")
	if lw.Code != http.StatusFound || !strings.HasPrefix(back, "https://spider.stupid.example/app?") || !strings.Contains(back, previewParam+"=") {
		t.Fatalf("logged in: %d %s", lw.Code, back)
	}
	w = previewAuth(b, "GET", back, "")
	if w.Code != http.StatusFound || w.Header().Get("Location") != page {
		t.Fatalf("the token is taken out of the link again: %d %s", w.Code, w.Header().Get("Location"))
	}
	cookie := previewCookieOf(t, w)

	if w = previewAuth(b, "POST", "https://spider.stupid.example/api/save", cookie); w.Code != http.StatusOK {
		t.Fatalf("with the cookie: %d", w.Code)
	}
	if w = previewAuth(b, "GET", "https://other.stupid.example/", cookie); w.Code != http.StatusFound {
		t.Fatalf("the cookie of one preview opened another: %d", w.Code)
	}
	if w = previewAuth(b, "GET", "https://other.stupid.example/?"+previewParam+"="+url.QueryEscape(cookie), ""); w.Code != http.StatusFound || len(w.Result().Cookies()) != 0 {
		t.Fatalf("a cookie worked as a login token: %d", w.Code)
	}
	b.Config.OAuth.AllowedUsers = nil
	if w = previewAuth(b, "GET", page, cookie); w.Code != http.StatusFound {
		t.Fatalf("someone taken out of allowed_users still got in: %d", w.Code)
	}
}

// TestPreviewShare checks that a preview share's link opens its preview and nothing else, until it is deleted or runs
// out, against the database on localhost:STUPID_BOT_TEST_DB_PORT.
func TestPreviewShare(t *testing.T) {
	port, _ := strconv.Atoi(os.Getenv("STUPID_BOT_TEST_DB_PORT"))
	if port == 0 {
		t.Skip("STUPID_BOT_TEST_DB_PORT isn't set")
	}
	b := previewTestBot()
	b.Config.Database.Port = port
	database, err := db.New(b.Config.Database)
	if err != nil {
		t.Fatal(err)
	}
	b.Database = database
	ctx := context.Background()

	if _, msg, _ := b.createPreviewShare(ctx, previewShareRequest{URL: "https://evil.com/"}, 0); msg == "" {
		t.Fatal("shared a link that isn't a preview")
	}

	// A share for an issue takes the issue's preview.
	issue, err := database.CreateIssue(ctx, dbsqlc.CreateIssueParams{Title: "Preview share test"})
	if err != nil {
		t.Fatal(err)
	}
	preview := "https://share-test.stupid.example/"
	if _, err = database.SetIssuePreview(ctx, dbsqlc.SetIssuePreviewParams{ID: issue.ID, PreviewURL: &preview}); err != nil {
		t.Fatal(err)
	}
	share, msg, err := b.createPreviewShare(ctx, previewShareRequest{IssueID: &issue.ID, Name: "for Max"}, 0)
	if err != nil || msg != "" || share.URL != preview || share.Host != "share-test.stupid.example" {
		t.Fatalf("share for an issue: %v %q %+v", err, msg, share)
	}
	link := previewShareLink(share)
	if link != preview+"?"+previewParam+"="+share.Code {
		t.Fatalf("share link: %q", link)
	}
	responses, _, err := b.issueResponses(ctx, []dbsqlc.Issue{issue})
	if err != nil || responses[0].PreviewShare == nil || responses[0].PreviewShare.Link != link {
		t.Fatalf("the issue doesn't show its preview share: %v %+v", err, responses[0].PreviewShare)
	}
	// The share's code is its own, it doesn't open the issue's share page.
	if _, err = database.GetIssueByShareCode(ctx, &share.Code); err == nil {
		t.Fatal("the preview share's code opened the issue's share page")
	}

	if w := previewAuth(b, "GET", "https://other.stupid.example/?"+previewParam+"="+share.Code, ""); len(w.Result().Cookies()) != 0 {
		t.Fatal("the share opened a preview it isn't for")
	}
	w := previewAuth(b, "GET", link, "")
	if w.Code != http.StatusFound || w.Header().Get("Location") != preview {
		t.Fatalf("share link: %d %s", w.Code, w.Header().Get("Location"))
	}
	cookie := previewCookieOf(t, w)
	if w = previewAuth(b, "GET", preview+"assets/app.js", cookie); w.Code != http.StatusOK {
		t.Fatalf("with the share cookie: %d", w.Code)
	}
	if _, err = database.DeletePreviewShare(ctx, share.ID); err != nil {
		t.Fatal(err)
	}
	if w = previewAuth(b, "GET", preview, cookie); w.Code != http.StatusFound {
		t.Fatalf("the share cookie still works after deleting the share: %d", w.Code)
	}

	// A share without an issue, which ran out.
	expired, err := database.CreatePreviewShare(ctx, dbsqlc.CreatePreviewShareParams{
		Code: "expiredcode", URL: preview, Host: "share-test.stupid.example",
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if w = previewAuth(b, "GET", previewShareLink(expired), ""); len(w.Result().Cookies()) != 0 {
		t.Fatal("a share that ran out still let someone in")
	}
	if _, err = database.DeleteIssue(ctx, issue.ID); err != nil {
		t.Fatal(err)
	}
}
