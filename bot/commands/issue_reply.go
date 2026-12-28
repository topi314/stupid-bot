package commands

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/jackc/pgx/v5"

	"github.com/topi314/stupid-bot/bot"
	"github.com/topi314/stupid-bot/internal/issues"
)

// issueReplyButton is the Reply button on notification DMs. It opens a form to comment on the issue, with files.
func (c *commands) issueReplyButton(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
	issue, ok, err := c.issueFromVars(e)
	if !ok {
		return err
	}
	return e.Modal(discord.ModalCreate{
		CustomID: fmt.Sprintf("/issue-reply/%d/send", issue.ID),
		// Form titles can be at most 45 characters long.
		Title: truncate(fmt.Sprintf("Reply to #%d %s", issue.ID, issue.Title), 45),
		Components: []discord.LayoutComponent{
			discord.NewLabel("Comment", discord.NewParagraphTextInput("comment").
				WithMaxLength(issues.MaxDescription).
				WithRequired(false).
				WithPlaceholder("Discord markdown works")),
			discord.NewLabel("Files", discord.FileUploadComponent{
				CustomID:  "files",
				MinValues: intPtr(0),
				MaxValues: 10,
			}),
		},
	})
}

func (c *commands) issueReplyModal(e *handler.ModalEvent) error {
	id, err := strconv.ParseInt(e.Vars["issue_id"], 10, 64)
	if err != nil {
		return e.CreateMessage(createError("invalid issue ID", err))
	}
	text := strings.TrimSpace(e.Data.Text("comment"))
	files := uploadedFiles(e.Data, "files")
	if text == "" && len(files) == 0 {
		return e.CreateMessage(createMsg("A comment needs some text or a file."))
	}
	// Saving the files can take longer than the 3 seconds Discord waits for an answer.
	if err = e.DeferCreateMessage(true); err != nil {
		return err
	}

	issue, err := c.Database.GetIssue(e.Ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = e.UpdateInteractionResponse(updateMsg(fmt.Sprintf("Issue #%d doesn't exist anymore.", id)))
		return err
	}
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to get issue", err))
		return err
	}
	comment, err := c.addComment(e.Ctx, issue.ID, text, e.User().ID, nil)
	if err != nil {
		_, err = e.UpdateInteractionResponse(updateError("failed to add comment", err))
		return err
	}

	content := fmt.Sprintf("Replied on #%d %s.", issue.ID, issue.Title)
	var saved int
	if len(files) > 0 {
		var failed []string
		saved, failed = c.SaveAttachments(e.Ctx, bot.CommentOwner(comment.ID), files)
		content += attachmentSummary(saved, failed)
	}
	c.NotifyComment(issue, comment, saved, bot.UserActor(e.User().ID))
	_, err = e.UpdateInteractionResponse(updateMsg(content))
	return err
}
