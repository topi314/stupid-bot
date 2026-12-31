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
	// Bot is whether a bot, like an AI agent through the MCP server, did it for UserID, with BotName as its name.
	Bot     bool
	BotName string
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

// name is who did it, like "topi", "🤖 Claude Code" or "Max (through the share link)".
func (b *Bot) actorName(ctx context.Context, a Actor) string {
	if a.Bot && a.BotName != "" {
		return "🤖 " + a.BotName
	}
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

// notification is what a DM says: what happened, like "topi commented", and what goes below the issue's title, like the
// comment.
type notification struct {
	what string
	body string
}

// NotifyNewIssue tells the users about a new issue.
func (b *Bot) NotifyNewIssue(issue dbsqlc.Issue, actor Actor) {
	b.notify(issue, actor, func(ctx context.Context) notification {
		return notification{what: "🆕 " + b.actorName(ctx, actor) + " created an issue", body: shortText(issue.Description, 1500)}
	})
}

// NotifyComment tells the users about a new comment, with files saying how many files it has, and wakes up the agents
// waiting for one.
func (b *Bot) NotifyComment(issue dbsqlc.Issue, comment dbsqlc.IssueComment, files int, actor Actor) {
	b.commentWaits.commented(issue.ID)
	b.notify(issue, actor, func(ctx context.Context) notification {
		body := shortText(comment.Content, 1500)
		if files > 0 {
			body += fmt.Sprintf("\n-# 📎 %d %s", files, plural(files, "file", "files"))
		}
		return notification{what: "💬 " + b.actorName(ctx, actor) + " commented", body: strings.TrimSpace(body)}
	})
}

// NotifyPreview tells the users that there is a preview to try out, which the Preview button opens.
func (b *Bot) NotifyPreview(issue dbsqlc.Issue, actor Actor) {
	b.notify(issue, actor, func(ctx context.Context) notification {
		return notification{what: "🔗 " + b.actorName(ctx, actor) + " added a preview", body: shortText(*issue.PreviewURL, 500)}
	})
}

// NotifyStatus tells the users that an issue's status changed from from to what it is now.
func (b *Bot) NotifyStatus(issue dbsqlc.Issue, from string, actor Actor) {
	if from == issue.Status {
		return
	}
	b.notify(issue, actor, func(ctx context.Context) notification {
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
		return notification{
			what: issues.StatusEmoji(issue.Status) + " " + b.actorName(ctx, actor) + " " + verb + " an issue",
			body: fmt.Sprintf("%s %s → %s %s", issues.StatusEmoji(from), issues.StatusLabel(from), issues.StatusEmoji(issue.Status), issues.StatusLabel(issue.Status)),
		}
	})
}

// notify sends a DM about the issue to everyone who should hear about what the actor did, in the background.
func (b *Bot) notify(issue dbsqlc.Issue, actor Actor, what func(ctx context.Context) notification) {
	recipients := b.recipients(actor)
	if len(recipients) == 0 || b.Discord == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		message := b.notificationMessage(issue, what(ctx))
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

// notificationMessage shows what happened to an issue in a container in its colour, with Reply, which opens a form to
// comment on it right from the DM, a link to its page when the website has a public URL and one to its preview.
func (b *Bot) notificationMessage(issue dbsqlc.Issue, n notification) discord.MessageCreate {
	title := fmt.Sprintf("### %s #%d %s", issues.StatusEmoji(issue.Status), issue.ID, shortText(issue.Title, 200))
	buttons := []discord.ActionRowSubComponent{
		discord.NewPrimaryButton("Reply", fmt.Sprintf("/issue-reply/%d", issue.ID)).WithEmoji(discord.ComponentEmoji{Name: "💬"}),
	}
	if base := b.publicBase(); base != "" {
		buttons = append(buttons, discord.NewLinkButton("Open", fmt.Sprintf("%s/issues/%d", base, issue.ID)))
	}
	if issue.PreviewURL != nil {
		buttons = append(buttons, discord.NewLinkButton("Preview", *issue.PreviewURL).WithEmoji(discord.ComponentEmoji{Name: "🔗"}))
	}
	components := []discord.ContainerSubComponent{discord.NewTextDisplay("-# " + shortText(n.what, 200) + "\n" + title)}
	if n.body != "" {
		components = append(components, discord.NewTextDisplay(n.body))
	}
	components = append(components, discord.NewActionRow(buttons...))

	color := 0x23a55a
	if len(issue.Projects) > 0 {
		color = issues.TagColor(issue.Projects[0])
	}
	return discord.MessageCreate{
		Components:      []discord.LayoutComponent{discord.NewContainer(components...).WithAccentColor(color)},
		Flags:           discord.MessageFlagIsComponentsV2,
		AllowedMentions: &discord.AllowedMentions{},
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
