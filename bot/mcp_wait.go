package bot

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/topi314/stupid-bot/internal/db/dbsqlc"
)

// An agent that asked something in a comment waits for the answer with wait_for_issue_comment, instead of stopping until
// someone tells it to look again. It wakes up as soon as a comment is made through the website, Discord or a share link,
// and looks in the database every so often too, in case the comment came another way.

const (
	defaultCommentWait = 10 * time.Minute
	maxCommentWait     = 30 * time.Minute
	commentPoll        = 30 * time.Second
)

// commentWaiters wakes up the agents waiting for comments on an issue. The zero value is ready to use.
type commentWaiters struct {
	mu      sync.Mutex
	waiting map[int64]chan struct{}
}

// wait returns a channel that is closed on the next comment on the issue.
func (w *commentWaiters) wait(issueID int64) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waiting == nil {
		w.waiting = map[int64]chan struct{}{}
	}
	ch, ok := w.waiting[issueID]
	if !ok {
		ch = make(chan struct{})
		w.waiting[issueID] = ch
	}
	return ch
}

// commented wakes up everyone waiting for a comment on the issue.
func (w *commentWaiters) commented(issueID int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ch, ok := w.waiting[issueID]; ok {
		close(ch)
		delete(w.waiting, issueID)
	}
}

type waitForCommentInput struct {
	ID             int64  `json:"id,omitempty" jsonschema:"The issue's number"`
	Issue          string `json:"issue,omitempty" jsonschema:"The issue's number like 12 or #12, or a link to it, when id isn't given"`
	AfterCommentID int64  `json:"after_comment_id,omitempty" jsonschema:"Only comments after this one count. When left out, the ones after the last comment made through the MCP server do, or the ones from now on when there is none, so an answer that came before this call isn't missed"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"How long to wait, 600 by default and at most 1800"`
}

// newComments are the comments after the given one that a bot didn't make.
func newComments(comments []dbsqlc.IssueComment, after int64) []int64 {
	var ids []int64
	for _, comment := range comments {
		if comment.ID > after && !comment.ViaBot {
			ids = append(ids, comment.ID)
		}
	}
	return ids
}

func (b *Bot) toolWaitForComment(ctx context.Context, _ *mcp.CallToolRequest, in waitForCommentInput) (*mcp.CallToolResult, any, error) {
	id := in.ID
	if id == 0 {
		var msg string
		var err error
		if id, msg, err = b.issueIDFrom(ctx, in.Issue); msg != "" || err != nil {
			if err != nil {
				return nil, nil, err
			}
			return toolError("%s", msg)
		}
	}
	timeout := defaultCommentWait
	if in.TimeoutSeconds > 0 {
		timeout = min(time.Duration(in.TimeoutSeconds)*time.Second, maxCommentWait)
	}
	if _, err := b.Database.GetIssue(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return toolError("There is no issue #%d", id)
	} else if err != nil {
		return nil, nil, err
	}

	after := in.AfterCommentID
	if after == 0 {
		// Fix what counts as new now, so a comment the agent makes while waiting doesn't move it.
		comments, err := b.Database.ListComments(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		// What came after the agent's last comment is new, or what comes from now on when it hasn't commented.
		var lastBot, last int64
		for _, comment := range comments {
			if comment.ViaBot {
				lastBot = comment.ID
			}
			last = max(last, comment.ID)
		}
		if lastBot > 0 {
			if found := newComments(comments, lastBot); len(found) > 0 {
				return b.newCommentsResult(ctx, id, found)
			}
		}
		after = last
	}

	done := ctx.Done()
	if b.ctx != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(b.ctx, cancel)
		defer stop()
		done = ctx.Done()
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := time.NewTicker(commentPoll)
	defer poll.Stop()
	for {
		// Wait before looking, so a comment made in between isn't missed.
		wake := b.commentWaits.wait(id)
		comments, err := b.Database.ListComments(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return toolError("Stopped waiting, the bot is shutting down or the call was cancelled")
			}
			return nil, nil, err
		}
		if found := newComments(comments, after); len(found) > 0 {
			return b.newCommentsResult(ctx, id, found)
		}
		select {
		case <-wake:
		case <-poll.C:
		case <-deadline.C:
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(
				"Nobody commented on issue #%d within %s. Call wait_for_issue_comment again with after_comment_id %d to keep waiting.",
				id, timeout, after,
			)}}}, nil, nil
		case <-done:
			return toolError("Stopped waiting, the bot is shutting down or the call was cancelled")
		}
	}
}

// newCommentsResult is the issue like get_issue shows it, saying which comments are new.
func (b *Bot) newCommentsResult(ctx context.Context, id int64, ids []int64) (*mcp.CallToolResult, any, error) {
	result, _, err := b.getIssueResult(ctx, id)
	if err != nil || result.IsError {
		return result, nil, err
	}
	note := &mcp.TextContent{Text: fmt.Sprintf("New comments on issue #%d: %v", id, ids)}
	result.Content = append([]mcp.Content{note}, result.Content...)
	return result, nil, nil
}
