// Package issues has the rules for issues that the Discord commands and the website share.
package issues

import (
	"fmt"
	"strings"
)

const (
	StatusOpen       = "open"
	StatusInProgress = "in_progress"
	StatusClosed     = "closed"

	MaxTitle       = 200
	MaxDescription = 4000
)

func ValidStatus(status string) bool {
	switch status {
	case StatusOpen, StatusInProgress, StatusClosed:
		return true
	}
	return false
}

func StatusLabel(status string) string {
	switch status {
	case StatusOpen:
		return "Open"
	case StatusInProgress:
		return "In progress"
	case StatusClosed:
		return "Closed"
	}
	return status
}

func StatusEmoji(status string) string {
	switch status {
	case StatusOpen:
		return "🟢"
	case StatusInProgress:
		return "🟡"
	case StatusClosed:
		return "🟣"
	}
	return "⚪"
}

// Validate trims the title and description and returns them, or a message for the user when something is wrong with the issue.
func Validate(title string, description string) (string, string, string) {
	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	if title == "" {
		return "", "", "An issue needs a title"
	}
	if len(title) > MaxTitle {
		return "", "", fmt.Sprintf("The title can be at most %d characters long", MaxTitle)
	}
	if len(description) > MaxDescription {
		return "", "", fmt.Sprintf("The description can be at most %d characters long", MaxDescription)
	}
	return title, description, ""
}
