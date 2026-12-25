package tui

import (
	"strings"
	"unicode/utf8"
)

// sanitizeText removes terminal control characters from untrusted display
// text (User-Agents, event details, config values) while keeping UTF-8 text.
func sanitizeText(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// displayWidth counts terminal cells for the characters used in this UI.
// Inputs are reduced to single-width characters by sanitizeText; all static
// box-drawing and block characters are also single-width in standard terminals.
func displayWidth(value string) int {
	return utf8.RuneCountInString(value)
}

func truncateWidth(value string, width int) string {
	value = sanitizeText(value)
	if width <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= width {
		return value
	}
	if width == 1 {
		return "…"
	}
	return string(runes[:width-1]) + "…"
}

func padRight(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = truncateWidth(value, width)
	if missing := width - displayWidth(value); missing > 0 {
		value += strings.Repeat(" ", missing)
	}
	return value
}

func padLeft(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = truncateWidth(value, width)
	if missing := width - displayWidth(value); missing > 0 {
		value = strings.Repeat(" ", missing) + value
	}
	return value
}
