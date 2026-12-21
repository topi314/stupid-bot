package bot

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/oauth2"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// The bot is in none of the servers it is used in, so it can't look up their names. Logging in with Discord once
// lets it read the names and icons of the servers you are in. The login is only used for that and not kept.

func (b *Bot) discordRedirectURL() string {
	return strings.TrimSuffix(b.Config.OAuth.PublicURL, "/") + "/api/discord/callback"
}

func (b *Bot) handleDiscordLogin(w http.ResponseWriter, r *http.Request) {
	if b.oauth == nil {
		writeError(w, http.StatusNotFound, "Discord login isn't set up, see oauth in the config")
		return
	}
	http.Redirect(w, r, b.oauth.GenerateAuthorizationURL(oauth2.AuthorizationURLParams{
		RedirectURI: b.discordRedirectURL(),
		Scopes:      []discord.OAuth2Scope{discord.OAuth2ScopeGuilds},
	}), http.StatusFound)
}

func (b *Bot) handleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	if b.oauth == nil {
		writeError(w, http.StatusNotFound, "Discord login isn't set up, see oauth in the config")
		return
	}
	query := r.URL.Query()
	if query.Get("error") != "" {
		discordLoginDone(w, r, 0, "Discord login was cancelled")
		return
	}

	session, _, err := b.oauth.StartSession(query.Get("code"), query.Get("state"), rest.WithCtx(r.Context()))
	if err != nil {
		slog.WarnContext(r.Context(), "failed to finish discord login", tint.Err(err))
		discordLoginDone(w, r, 0, "Discord login failed, please try again")
		return
	}

	guilds, err := b.userGuilds(r.Context(), session.AccessToken)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to get servers", tint.Err(err))
		discordLoginDone(w, r, 0, "Couldn't get your servers from Discord, please try again")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	for _, guild := range guilds {
		var iconURL string
		if icon := guild.IconURL(); icon != nil {
			iconURL = *icon
		}
		if err = b.Database.UpsertGuild(ctx, dbsqlc.UpsertGuildParams{ID: int64(guild.ID), Name: guild.Name, IconUrl: iconURL}); err != nil {
			b.internalError(w, r, "failed to save server", err)
			return
		}
	}
	// The button refreshes all names, so forget the cached user names and failed server lookups too.
	b.names.clear()
	slog.InfoContext(ctx, "saved server names from discord login", slog.Int("servers", len(guilds)))
	discordLoginDone(w, r, len(guilds), "")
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

// discordLoginDone sends the browser back to the overview, which says how it went.
func discordLoginDone(w http.ResponseWriter, r *http.Request, servers int, problem string) {
	values := url.Values{}
	if problem != "" {
		values.Set("discord_error", problem)
	} else {
		values.Set("discord_servers", strconv.Itoa(servers))
	}
	http.Redirect(w, r, "/?"+values.Encode(), http.StatusFound)
}
