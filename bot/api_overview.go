package bot

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/disgoorg/disgo/rest"

	"github.com/topi314/stupid-bot/internal/issues"
	"github.com/topi314/stupid-bot/internal/version"
)

func (b *Bot) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type botInfo struct {
	ID           Snowflake `json:"id"`
	Name         string    `json:"name"`
	AvatarURL    string    `json:"avatar_url"`
	Connected    bool      `json:"connected"`
	LatencyMS    int64     `json:"latency_ms"`
	UserInstalls *int      `json:"user_installs"`
	Commands     int       `json:"commands"`
	Version      string    `json:"version"`
	Commit       string    `json:"commit"`
	SourceURL    string    `json:"source_url"`
	GoVersion    string    `json:"go_version"`
	StartedAt    time.Time `json:"started_at"`
	// DiscordLogin is whether the website can log in with Discord to read server names.
	DiscordLogin bool `json:"discord_login"`
}

type openIssueResponse struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

type counterResponse struct {
	ID    int64 `json:"id"`
	Count int64 `json:"count"`
}

type overviewResponse struct {
	Bot         botInfo           `json:"bot"`
	Notes       int64             `json:"notes"`
	Counters    int64             `json:"counters"`
	Clicks      int64             `json:"clicks"`
	Issues      map[string]int64  `json:"issues"`
	TopCounters []counterResponse `json:"top_counters"`
	// OpenIssues are the issues still to do, in progress first.
	OpenIssues []openIssueResponse `json:"open_issues"`
}

func (b *Bot) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	notes, err := b.Database.CountNotes(ctx)
	if err != nil {
		b.internalError(w, r, "failed to count notes", err)
		return
	}
	stats, err := b.Database.CounterStats(ctx)
	if err != nil {
		b.internalError(w, r, "failed to get counter stats", err)
		return
	}
	top, err := b.Database.ListTopCounters(ctx, 10)
	if err != nil {
		b.internalError(w, r, "failed to list counters", err)
		return
	}

	issueCounts, err := b.Database.CountIssuesByStatus(ctx)
	if err != nil {
		b.internalError(w, r, "failed to count issues", err)
		return
	}
	issuesByStatus := map[string]int64{
		issues.StatusOpen:       0,
		issues.StatusInProgress: 0,
		issues.StatusClosed:     0,
	}
	for _, count := range issueCounts {
		issuesByStatus[count.Status] = count.Count
	}

	// ListIssues sorts the issues in progress first, then the open ones, then the closed ones, newest first.
	allIssues, err := b.Database.ListIssues(ctx, nil)
	if err != nil {
		b.internalError(w, r, "failed to list issues", err)
		return
	}
	openIssues := make([]openIssueResponse, 0, 10)
	for _, issue := range allIssues {
		if issue.Status == issues.StatusClosed || len(openIssues) == 10 {
			break
		}
		openIssues = append(openIssues, openIssueResponse{ID: issue.ID, Title: issue.Title, Status: issue.Status, UpdatedAt: issue.UpdatedAt.Time})
	}

	topCounters := make([]counterResponse, 0, len(top))
	for _, counter := range top {
		topCounters = append(topCounters, counterResponse{ID: counter.ID, Count: counter.Count})
	}

	writeJSON(w, http.StatusOK, overviewResponse{
		Bot:         b.botInfo(ctx),
		Notes:       notes,
		Counters:    stats.Counters,
		Clicks:      stats.Clicks,
		Issues:      issuesByStatus,
		TopCounters: topCounters,
		OpenIssues:  openIssues,
	})
}

func (b *Bot) botInfo(ctx context.Context) botInfo {
	info := botInfo{
		ID:           Snowflake(b.Discord.ApplicationID),
		Commands:     len(b.Commands),
		Version:      b.Version,
		Commit:       b.Commit,
		SourceURL:    version.SourceURL,
		GoVersion:    version.GoVersion,
		StartedAt:    b.Started,
		DiscordLogin: b.oauth != nil,
	}
	if self, ok := b.Discord.Caches.SelfUser(); ok {
		info.ID = Snowflake(self.ID)
		info.Name = self.EffectiveName()
		info.AvatarURL = self.EffectiveAvatarURL()
	}
	info.Connected = b.Connected()
	if info.Connected {
		info.LatencyMS = b.Discord.Gateway.Latency().Milliseconds()
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if app, err := b.Discord.Rest.GetCurrentApplication(rest.WithCtx(ctx)); err == nil {
		info.UserInstalls = app.ApproximateUserInstallCount
		if info.Name == "" {
			info.Name = app.Name
		}
	} else {
		slog.WarnContext(ctx, "failed to get application", slog.Any("err", err))
	}
	return info
}
