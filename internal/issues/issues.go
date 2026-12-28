// Package issues has the rules for issues that the Discord commands and the website share.
package issues

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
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

const (
	MaxTags           = 10
	MaxTagLength      = 50
	projectSeparators = ",\n"
)

// ParseTags splits a comma separated list of projects or labels, like "bot, website".
func ParseTags(s string) []string {
	return CleanTags(strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(projectSeparators, r) }))
}

// CleanTags trims projects or labels, drops empty ones and duplicates (ignoring case), cuts them to MaxTagLength and
// keeps at most MaxTags of them. It never returns nil, so an empty list clears an issue's projects or labels.
func CleanTags(projects []string) []string {
	cleaned := make([]string, 0, len(projects))
	seen := map[string]bool{}
	for _, project := range projects {
		project = strings.Join(strings.Fields(project), " ")
		project = strings.TrimPrefix(project, "#")
		if len(project) > MaxTagLength {
			project = strings.TrimSpace(project[:MaxTagLength])
		}
		key := strings.ToLower(project)
		if project == "" || seen[key] {
			continue
		}
		seen[key] = true
		cleaned = append(cleaned, project)
		if len(cleaned) == MaxTags {
			break
		}
	}
	return cleaned
}

// TitleFrom makes a title from a description's first line, for when nobody named the issue.
func TitleFrom(description string) string {
	for _, line := range strings.Split(description, "\n") {
		line = strings.TrimSpace(line)
		// Leave out markdown like headings, lists, quotes and code fences.
		line = strings.TrimSpace(strings.TrimLeft(line, "#>-*`0123456789. "))
		if line == "" {
			continue
		}
		if len(line) <= MaxTitle {
			return line
		}
		// Cut on a rune boundary, so the title stays valid UTF-8.
		cut := MaxTitle - len("…")
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		return strings.TrimSpace(line[:cut]) + "…"
	}
	return "Untitled issue"
}

// TagHue is a project's or label's colour as a hue from 0 to 359, from the FNV-1a hash of its lowercased name. The
// website computes the same in frontend/app/utils/projects.ts, so it has the same colour everywhere.
func TagHue(project string) int {
	hash := uint32(2166136261)
	for _, b := range []byte(strings.ToLower(project)) {
		hash ^= uint32(b)
		hash *= 16777619
	}
	return int(hash % 360)
}

// TagColor is a project's or label's colour as RGB, like 0x5865f2, for Discord embeds.
func TagColor(project string) int {
	// 65% saturation and 55% lightness are bright enough on Discord's light and dark themes.
	return hslColor(TagHue(project), 0.65, 0.55)
}

// hslColor turns a hue (0 to 359), saturation and lightness (0 to 1) into RGB.
func hslColor(hue int, s float64, l float64) int {
	h := float64(hue)
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return int(math.Round((r+m)*255))<<16 | int(math.Round((g+m)*255))<<8 | int(math.Round((b+m)*255))
}
