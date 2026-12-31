package commands

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
	"github.com/topi314/stupid-bot/internal/issues"
)

// The bot's messages use Discord's components v2: containers with text, separators and buttons instead of embeds.

// noMentions keeps mentions in the bot's messages from pinging anyone.
var noMentions = &discord.AllowedMentions{}

// v2Message is a components v2 message, ephemeral when asked for.
func v2Message(ephemeral bool, components ...discord.LayoutComponent) discord.MessageCreate {
	flags := discord.MessageFlagIsComponentsV2
	if ephemeral {
		flags |= discord.MessageFlagEphemeral
	}
	return discord.MessageCreate{
		Components:      components,
		Flags:           flags,
		AllowedMentions: noMentions,
	}
}

// v2Update replaces a message with components v2. Content and embeds are cleared, since v2 messages can't have them.
func v2Update(components ...discord.LayoutComponent) discord.MessageUpdate {
	flags := discord.MessageFlagIsComponentsV2
	content := ""
	return discord.MessageUpdate{
		Content:         &content,
		Embeds:          &[]discord.Embed{},
		Components:      &components,
		Flags:           &flags,
		AllowedMentions: noMentions,
	}
}

// v2Text is a line of text above a container, like "Issue created!".
func v2Text(text string) discord.TextDisplayComponent {
	return discord.NewTextDisplay(text)
}

// cut cuts text to at most max bytes on a rune boundary, with … when it was cut.
func cut(text string, max int) string {
	text = strings.TrimSpace(text)
	if len(text) <= max {
		return text
	}
	end := max - len("…")
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return strings.TrimSpace(text[:end]) + "…"
}

func timestamp(t time.Time) string {
	return discord.FormattedTimestampMention(t.Unix(), discord.TimestampStyleRelative)
}

// issueURL is the issue's page on the website, empty when the website has no public URL.
func (c *commands) issueURL(id int64) string {
	if base := strings.TrimSuffix(c.Config.OAuth.PublicURL, "/"); base != "" {
		return fmt.Sprintf("%s/issues/%d", base, id)
	}
	return ""
}

// tagLine shows an issue's projects and labels, like `bot` `website` · bug.
func tagLine(issue dbsqlc.Issue) string {
	var parts []string
	if len(issue.Projects) > 0 {
		parts = append(parts, projectList(issue.Projects))
	}
	if len(issue.Labels) > 0 {
		labels := make([]string, len(issue.Labels))
		for i, label := range issue.Labels {
			labels[i] = "🔖 " + label
		}
		parts = append(parts, strings.Join(labels, " "))
	}
	return strings.Join(parts, " · ")
}

// issueColor is the colour of an issue's card: its first project's, or its status'.
func issueColor(issue dbsqlc.Issue) int {
	if len(issue.Projects) > 0 {
		return issues.TagColor(issue.Projects[0])
	}
	switch issue.Status {
	case issues.StatusInProgress:
		return 0xf0b232
	case issues.StatusClosed:
		return 0x8e6ee6
	}
	return 0x23a55a
}

// nextStatus is what the issue's main button moves it to: open → in progress → closed, and closed issues reopen.
func nextStatus(status string) (string, string, string) {
	switch status {
	case issues.StatusOpen:
		return issues.StatusInProgress, "Start", "▶️"
	case issues.StatusInProgress:
		return issues.StatusClosed, "Close", "✅"
	}
	return issues.StatusOpen, "Reopen", "🔄"
}

// issueCard shows an issue as a container: its title, status, projects and labels, description, where it is from, and
// buttons to move it on, comment on it, touch it up and open it on the website.
func (c *commands) issueCard(ctx context.Context, issue dbsqlc.Issue) discord.ContainerComponent {
	header := fmt.Sprintf("### %s #%d %s", issues.StatusEmoji(issue.Status), issue.ID, cut(issue.Title, issues.MaxTitle))
	status := fmt.Sprintf("**%s**", issues.StatusLabel(issue.Status))
	if tags := tagLine(issue); tags != "" {
		status += " · " + tags
	}

	description := cut(issue.Description, 1800)
	if description == "" {
		description = "*No description*"
	}

	meta := []string{"Opened " + timestamp(issue.CreatedAt.Time)}
	switch {
	case issue.CreatedByAgent != nil:
		meta[0] += " by 🤖 " + cut(strings.Join(strings.Fields(*issue.CreatedByAgent), " "), 50)
	case issue.CreatedBy != 0:
		meta[0] += " by " + discord.UserMention(snowflake.ID(issue.CreatedBy))
	}
	if issue.ClosedAt.Valid {
		meta = append(meta, "closed "+timestamp(issue.ClosedAt.Time))
	} else if issue.UpdatedAt.Time.Sub(issue.CreatedAt.Time) > time.Minute {
		meta = append(meta, "updated "+timestamp(issue.UpdatedAt.Time))
	}
	if issue.SourceURL != nil {
		meta = append(meta, "[from a message]("+*issue.SourceURL+")")
	}
	// A link, not a button, since the row is full with the touch up buttons.
	if issue.PreviewURL != nil {
		meta = append(meta, "[🔗 preview]("+*issue.PreviewURL+")")
	}
	if counts, err := c.Database.CountComments(ctx, []int64{issue.ID}); err == nil && len(counts) > 0 && counts[0].Count > 0 {
		meta = append(meta, fmt.Sprintf("💬 %d", counts[0].Count))
	}
	if files, err := c.Database.ListIssueAttachments(ctx, []int64{issue.ID}); err == nil && len(files) > 0 {
		meta = append(meta, fmt.Sprintf("📎 %d", len(files)))
	}
	if issue.OriginalDescription != nil {
		meta = append(meta, "✨ touched up")
	}

	next, label, emoji := nextStatus(issue.Status)
	buttons := []discord.ActionRowSubComponent{
		discord.NewSecondaryButton(label, fmt.Sprintf("/issue-status/%d/%s", issue.ID, next)).WithEmoji(discord.ComponentEmoji{Name: emoji}),
		discord.NewSecondaryButton("Comment", fmt.Sprintf("/issue-reply/%d", issue.ID)).WithEmoji(discord.ComponentEmoji{Name: "💬"}),
	}
	if c.AI != nil {
		buttons = append(buttons, discord.NewSecondaryButton("", fmt.Sprintf("/issue-ai/%d/touch-up", issue.ID)).WithEmoji(discord.ComponentEmoji{Name: "✨"}))
		if issue.OriginalDescription != nil {
			buttons = append(buttons, discord.NewSecondaryButton("Restore original", fmt.Sprintf("/issue-ai/%d/restore", issue.ID)).WithEmoji(discord.ComponentEmoji{Name: "↩️"}))
		}
	}
	if url := c.issueURL(issue.ID); url != "" {
		buttons = append(buttons, discord.NewLinkButton("Open", url))
	}

	return discord.NewContainer(
		discord.NewTextDisplay(header+"\n"+status),
		discord.NewTextDisplay(description),
		discord.NewSmallSeparator(),
		discord.NewTextDisplay("-# "+strings.Join(meta, " · ")),
		discord.NewActionRow(buttons...),
	).WithAccentColor(issueColor(issue))
}

// issueMessage is an issue's card, with a line about what happened above it when note isn't empty.
func (c *commands) issueMessage(ctx context.Context, issue dbsqlc.Issue, note string) []discord.LayoutComponent {
	var components []discord.LayoutComponent
	if note != "" {
		components = append(components, v2Text(note))
	}
	return append(components, c.issueCard(ctx, issue))
}

// listStore keeps the filters of the lists the bot sent, so their buttons can page through them. Discord only lets
// buttons carry 100 characters, which isn't enough for the filters. Lists are forgotten after a while and when the bot
// restarts, then their buttons ask to run the command again.
type listStore struct {
	mu    sync.Mutex
	lists map[string]*storedList
}

type storedList struct {
	state   any
	expires time.Time
}

const listAge = 15 * time.Minute

func (s *listStore) put(state any) string {
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	key := hex.EncodeToString(id)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lists == nil {
		s.lists = map[string]*storedList{}
	}
	now := time.Now()
	for k, list := range s.lists {
		if now.After(list.expires) {
			delete(s.lists, k)
		}
	}
	s.lists[key] = &storedList{state: state, expires: now.Add(listAge)}
	return key
}

// get returns a list's state, and keeps it around longer since it is used.
func (s *listStore) get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, ok := s.lists[key]
	if !ok || time.Now().After(list.expires) {
		return nil, false
	}
	list.expires = time.Now().Add(listAge)
	return list.state, true
}

const listTooOld = "This list is too old to page through, run the command again."

// pageButtons are the ◀ and ▶ buttons of a list, with where it is in between. route is the custom ID before the page.
func pageButtons(route string, page int, pages int) discord.ActionRowComponent {
	return discord.NewActionRow(
		discord.NewSecondaryButton("", fmt.Sprintf("%s/%d", route, page-1)).WithEmoji(discord.ComponentEmoji{Name: "◀️"}).WithDisabled(page <= 0),
		discord.NewSecondaryButton(fmt.Sprintf("%d / %d", page+1, pages), route+"/current").WithDisabled(true),
		discord.NewSecondaryButton("", fmt.Sprintf("%s/%d", route, page+1)).WithEmoji(discord.ComponentEmoji{Name: "▶️"}).WithDisabled(page >= pages-1),
	)
}

// pageOf clamps page to the pages a list of n items has, and returns where the page starts and ends.
func pageOf(page int, n int, perPage int) (int, int, int, int) {
	pages := max(1, (n+perPage-1)/perPage)
	page = min(max(page, 0), pages-1)
	start := page * perPage
	return page, pages, start, min(start+perPage, n)
}
