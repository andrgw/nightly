// Package text cleans up text before it is drawn in the terminal: task
// names typed by the user, and names sent by other people in a room.
package text

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// maxMarks caps how many combining marks can stack on one character, so a
// name can't pile accents high enough to draw over neighboring lines.
const maxMarks = 2

// Clean makes s safe and tidy to show: whitespace becomes single spaces;
// characters that aren't printable (terminal escape codes, invisible
// formatting, text-direction overrides) and blank filler characters are
// dropped; stacked combining marks are capped; and the result is cut to
// limit characters. It returns "" if nothing visible is left.
func Clean(s string, limit int) string {
	var b strings.Builder
	marks := 0
	pendingSpace := false
	visible := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			pendingSpace = b.Len() > 0
			marks = 0
			continue
		case isFiller(r) || !unicode.IsPrint(r):
			continue
		case unicode.Is(unicode.M, r):
			if marks >= maxMarks {
				continue
			}
			marks++
		default:
			marks = 0
			visible = true
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	if !visible {
		return ""
	}
	out := b.String()
	if rs := []rune(out); len(rs) > limit {
		out = strings.TrimSpace(string(rs[:limit]))
	}
	return out
}

// Fit cuts s to at most cells columns wide, as the terminal draws it, so
// wide characters can't make a short string take up a lot of room.
func Fit(s string, cells int) string {
	if ansi.StringWidth(s) <= cells {
		return s
	}
	return strings.TrimSpace(ansi.Truncate(s, cells, ""))
}

// isFiller reports whether r is dropped although it's printable: it draws
// as blank space, which would let a name look empty, or it modifies the
// character before it in ways terminals don't agree on how wide to draw,
// which would let a name push the layout out of line.
func isFiller(r rune) bool {
	switch {
	case r == 0x115F, r == 0x1160, // Hangul choseong and jungseong fillers
		r == 0x3164, r == 0xFFA0, // Hangul filler, halfwidth Hangul filler
		r == 0x2800,              // braille pattern blank
		r == 0x17B4, r == 0x17B5, // Khmer inherent vowels
		r == 0x180E: // Mongolian vowel separator
		return true
	case r >= 0x1F3FB && r <= 0x1F3FF: // emoji skin tones
		return true
	case r >= 0xFE00 && r <= 0xFE0F: // variation selectors
		return true
	}
	return false
}
