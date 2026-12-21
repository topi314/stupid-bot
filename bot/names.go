package bot

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

const (
	// nameCacheAge is how long a looked up name is used before asking Discord again.
	nameCacheAge = 6 * time.Hour
	// nameMissAge is how long Discord is not asked again about something it didn't answer for.
	nameMissAge = 10 * time.Minute
)

// mentionPattern finds user and channel mentions in text, so their names can be shown too.
var mentionPattern = regexp.MustCompile(`<(@!?|#)(\d+)>`)

type userName struct {
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

type guildName struct {
	Name    string `json:"name"`
	IconURL string `json:"icon_url"`
}

type channelName struct {
	Name    string    `json:"name"`
	GuildID Snowflake `json:"guild_id"`
}

// names are the names of the users, channels and servers a response mentions, by ID. What the bot can't find is left
// out, and the website shows the ID instead.
type names struct {
	Users    map[string]userName    `json:"users"`
	Channels map[string]channelName `json:"channels"`
	Guilds   map[string]guildName   `json:"guilds"`
}

// nameRequest collects the IDs a response mentions.
type nameRequest struct {
	users    []snowflake.ID
	channels []snowflake.ID
	guilds   []snowflake.ID
}

func (r *nameRequest) user(id int64) {
	if id > 0 {
		r.users = append(r.users, snowflake.ID(id))
	}
}

func (r *nameRequest) channel(id int64) {
	if id > 0 {
		r.channels = append(r.channels, snowflake.ID(id))
	}
}

func (r *nameRequest) guild(id int64) {
	if id > 0 {
		r.guilds = append(r.guilds, snowflake.ID(id))
	}
}

// mentions adds the users and channels mentioned in text.
func (r *nameRequest) mentions(text string) {
	for _, match := range mentionPattern.FindAllStringSubmatch(text, -1) {
		id, err := snowflake.Parse(match[2])
		if err != nil {
			continue
		}
		if match[1] == "#" {
			r.channels = append(r.channels, id)
		} else {
			r.users = append(r.users, id)
		}
	}
}

type cachedName[T any] struct {
	value   T
	ok      bool
	expires time.Time
}

// nameCache keeps what Discord said about users and servers, so the website doesn't ask it on every page load.
type nameCache struct {
	mu     sync.Mutex
	users  map[snowflake.ID]cachedName[userName]
	guilds map[snowflake.ID]cachedName[guildName]
}

func newNameCache() *nameCache {
	return &nameCache{
		users:  map[snowflake.ID]cachedName[userName]{},
		guilds: map[snowflake.ID]cachedName[guildName]{},
	}
}

// clear forgets everything cached, so names are looked up again.
func (c *nameCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.users)
	clear(c.guilds)
}

// resolveNames looks up the names of everything in the request.
func (b *Bot) resolveNames(ctx context.Context, request nameRequest) names {
	result := names{
		Users:    map[string]userName{},
		Channels: map[string]channelName{},
		Guilds:   map[string]guildName{},
	}

	for _, id := range unique(request.users) {
		if name, ok := b.userName(ctx, id); ok {
			result.Users[id.String()] = name
		}
	}

	// Channels are only known from interactions, see commands.rememberChannel.
	channelIDs := unique(request.channels)
	if len(channelIDs) > 0 {
		channels, err := b.Database.ListChannels(ctx, toInt64s(channelIDs))
		if err != nil {
			slog.WarnContext(ctx, "failed to list channel names", tint.Err(err))
		}
		for _, channel := range channels {
			result.Channels[snowflake.ID(channel.ID).String()] = channelName{Name: channel.Name, GuildID: Snowflake(channel.GuildID)}
			request.guild(channel.GuildID)
		}
	}

	guildIDs := unique(request.guilds)
	if len(guildIDs) > 0 {
		guilds, err := b.Database.ListGuilds(ctx, toInt64s(guildIDs))
		if err != nil {
			slog.WarnContext(ctx, "failed to list server names", tint.Err(err))
		}
		known := map[snowflake.ID]bool{}
		for _, guild := range guilds {
			known[snowflake.ID(guild.ID)] = true
			result.Guilds[snowflake.ID(guild.ID).String()] = guildName{Name: guild.Name, IconURL: guild.IconUrl}
		}
		for _, id := range guildIDs {
			if known[id] {
				continue
			}
			if name, ok := b.guildPreviewName(ctx, id); ok {
				result.Guilds[id.String()] = name
			}
		}
	}

	return result
}

func (b *Bot) userName(ctx context.Context, id snowflake.ID) (userName, bool) {
	b.names.mu.Lock()
	cached, ok := b.names.users[id]
	b.names.mu.Unlock()
	if ok && time.Now().Before(cached.expires) {
		return cached.value, cached.ok
	}

	user, err := b.Discord.Rest.GetUser(id, rest.WithCtx(ctx))
	entry := cachedName[userName]{expires: time.Now().Add(nameMissAge)}
	if err != nil {
		slog.DebugContext(ctx, "failed to look up user", slog.String("user_id", id.String()), tint.Err(err))
	} else {
		entry = cachedName[userName]{
			value:   userName{Name: user.EffectiveName(), AvatarURL: user.EffectiveAvatarURL()},
			ok:      true,
			expires: time.Now().Add(nameCacheAge),
		}
	}

	b.names.mu.Lock()
	b.names.users[id] = entry
	b.names.mu.Unlock()
	return entry.value, entry.ok
}

// guildPreviewName asks Discord for a server's public preview, which only servers in Server Discovery have, since the
// bot is not in the servers it is used in.
func (b *Bot) guildPreviewName(ctx context.Context, id snowflake.ID) (guildName, bool) {
	b.names.mu.Lock()
	cached, ok := b.names.guilds[id]
	b.names.mu.Unlock()
	if ok && time.Now().Before(cached.expires) {
		return cached.value, cached.ok
	}

	preview, err := b.Discord.Rest.GetGuildPreview(id, rest.WithCtx(ctx))
	entry := cachedName[guildName]{expires: time.Now().Add(nameMissAge)}
	if err == nil {
		name := guildName{Name: preview.Name}
		if preview.Icon != nil {
			name.IconURL = fmt.Sprintf("https://cdn.discordapp.com/icons/%s/%s.png", id, *preview.Icon)
		}
		entry = cachedName[guildName]{value: name, ok: true, expires: time.Now().Add(nameCacheAge)}
		if err = b.Database.UpsertGuild(ctx, dbsqlc.UpsertGuildParams{ID: int64(id), Name: name.Name, IconUrl: name.IconURL}); err != nil {
			slog.WarnContext(ctx, "failed to remember server", slog.String("guild_id", id.String()), tint.Err(err))
		}
	}

	b.names.mu.Lock()
	b.names.guilds[id] = entry
	b.names.mu.Unlock()
	return entry.value, entry.ok
}

func unique(ids []snowflake.ID) []snowflake.ID {
	slices.Sort(ids)
	return slices.Compact(ids)
}

func toInt64s(ids []snowflake.ID) []int64 {
	out := make([]int64, len(ids))
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}
