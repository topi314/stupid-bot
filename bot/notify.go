package bot

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
	"github.com/topi314/tint"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

// The bot sends Discord DMs about issues to notifications.user_ids: new issues, comments and status changes, unless they
// did it themselves. What a bot like an AI agent does for them through the MCP server counts as someone else's.

type NotificationsConfig struct {
	// UserIDs get the DMs. Nobody does while it is empty.
	UserIDs []snowflake.ID `toml:"user_ids"`
}

func (c NotificationsConfig) String() string {
	return fmt.Sprintf("\n   UserIDs: %v", c.UserIDs)
}

// Actor is who did something to an issue.
type Actor struct {
	// UserID is the Discord user, or the user a bot acted for. 0 when nobody is logged in.
	UserID snowflake.ID
	// Bot is whether a bot, like an AI agent through the MCP server, did it for UserID.
	Bot bool
	// Share is whether someone without a login did it through a share link, with ShareName as the name they gave.
	Share     bool
	ShareName string
}

// UserActor is someone who did something themselves, 0 when nobody is logged in.
func UserActor(id snowflake.ID) Actor {
	return Actor{UserID: id}
}

// notifies reports whether recipient hears about what the actor did. Nobody needs to hear about their own doings.
func (a Actor) notifies(recipient snowflake.ID) bool {
	return a.Bot || a.Share || a.UserID != recipient
}

// name is who did it, like "topi", "a bot for topi" or "Max (through the share link)".
func (b *Bot) actorName(ctx context.Context, a Actor) string {
	if a.Share {
		if a.ShareName != "" {
			return a.ShareName + " (through the share link)"
		}
		return "Someone through the share link"
	}
	user := "Someone on the website"
	if a.UserID != 0 {
		user = a.UserID.String()
		if name, ok := b.userName(ctx, a.UserID); ok && name.Name != "" {
			user = name.Name
		}
	}
	if a.Bot {
		return "🤖 A bot for " + user
	}
	return user
}

// dmChannels remembers the DM channels with the users, so they are only opened once.
type dmChannels struct {
	mu       sync.Mutex
	channels map[snowflake.ID]snowflake.ID
}

func (b *Bot) recipients(actor Actor) []snowflake.ID {
	var recipients []snowflake.ID
	for _, id := range b.Config.Notifications.UserIDs {
		if actor.notifies(id) && !slices.Contains(recipients, id) {
			recipients = append(recipients, id)
		}
	}
	return recipients
}

// NotifyNewIssue tells the users about a new issue.
func (b *Bot) NotifyNewIssue(issue dbsqlc.Issue, actor Actor) {
	b.notify(issue.ID, actor, func(ctx context.Context) discord.Embed {
		embed := b.notificationEmbed(issue, b.actorName(ctx, actor)+" created an issue")
		embed.Description = shortText(issue.Description, 1000)
		return embed
	})
}

// NotifyComment tells the users about a new comment, with files saying how many files it has.
func (b *Bot) NotifyComment(issue dbsqlc.Issue, comment dbsqlc.IssueComment, files int, actor Actor) {
	b.notify(issue.ID, actor, func(ctx context.Context) discord.Embed {
		embed := b.notificationEmbed(issue, b.actorName(ctx, actor)+" commented")
		description := shortText(comment.Content, 1000)
		if files > 0 {
			description += fmt.Sprintf("\n-# 📎 %d %s", files, plural(files, "file", "files"))
		}
		embed.Description = strings.TrimSpace(description)
		return embed
	})
}

// NotifyStatus tells the users that an issue's status changed from from to what it is now.
func (b *Bot) NotifyStatus(issue dbsqlc.Issue, from string, actor Actor) {
	if from == issue.Status {
		return
	}
	b.notify(issue.ID, actor, func(ctx context.Context) discord.Embed {
		verb := "changed the status of"
		switch issue.Status {
		case issues.StatusClosed:
			verb = "closed"
		case issues.StatusInProgress:
			verb = "started"
		case issues.StatusOpen:
			if from == issues.StatusClosed {
				verb = "reopened"
			}
		}
		embed := b.notificationEmbed(issue, b.actorName(ctx, actor)+" "+verb+" an issue")
		embed.Description = fmt.Sprintf("%s %s → %s %s", issues.StatusEmoji(from), issues.StatusLabel(from), issues.StatusEmoji(issue.Status), issues.StatusLabel(issue.Status))
		return embed
	})
}

// notify sends the embed about the issue to everyone who should hear about what the actor did, in the background.
func (b *Bot) notify(issueID int64, actor Actor, embed func(ctx context.Context) discord.Embed) {
	recipients := b.recipients(actor)
	if len(recipients) == 0 || b.Discord == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		message := discord.MessageCreate{
			Embeds: []discord.Embed{embed(ctx)},
			// Reply opens a form to comment on the issue right from the DM.
			Components: []discord.LayoutComponent{
				discord.NewActionRow(discord.NewPrimaryButton("💬 Reply", fmt.Sprintf("/issue-reply/%d", issueID))),
			},
		}
		for _, recipient := range recipients {
			if err := b.sendDM(recipient, message); err != nil {
				slog.Warn("failed to send notification", slog.String("user_id", recipient.String()), tint.Err(err))
			}
		}
	}()
}

func (b *Bot) sendDM(userID snowflake.ID, message discord.MessageCreate) error {
	b.dms.mu.Lock()
	channelID, ok := b.dms.channels[userID]
	b.dms.mu.Unlock()
	if !ok {
		channel, err := b.Discord.Rest.CreateDMChannel(userID)
		if err != nil {
			return fmt.Errorf("failed to open DM: %w", err)
		}
		channelID = channel.ID()
		b.dms.mu.Lock()
		if b.dms.channels == nil {
			b.dms.channels = map[snowflake.ID]snowflake.ID{}
		}
		b.dms.channels[userID] = channelID
		b.dms.mu.Unlock()
	}
	_, err := b.Discord.Rest.CreateMessage(channelID, message)
	return err
}

// notificationEmbed shows an issue with what happened to it, linking to its page when the website has a public URL.
func (b *Bot) notificationEmbed(issue dbsqlc.Issue, what string) discord.Embed {
	var url string
	if base := b.publicBase(); base != "" {
		url = fmt.Sprintf("%s/issues/%d", base, issue.ID)
	}
	var color int
	if len(issue.Projects) > 0 {
		color = issues.ProjectColor(issue.Projects[0])
	}
	return discord.Embed{
		Author:    &discord.EmbedAuthor{Name: shortText(what, 256)},
		Title:     shortText(fmt.Sprintf("%s #%d %s", issues.StatusEmoji(issue.Status), issue.ID, issue.Title), 256),
		URL:       url,
		Color:     color,
		Timestamp: timePtr(time.Now()),
	}
}

// shortText cuts text to at most max bytes, on a rune boundary, with … when it was cut.
func shortText(text string, max int) string {
	text = strings.TrimSpace(text)
	if len(text) <= max {
		return text
	}
	cut := max - len("…")
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return strings.TrimSpace(text[:cut]) + "…"
}

func plural(n int, one string, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func timePtr(t time.Time) *time.Time {
	return &t
}
