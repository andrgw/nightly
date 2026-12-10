// Package text cleans up text before it is drawn in the terminal: task
// names typed by the user, and names sent by other people in a room.
package text

import (
	"strings"
	"unicode"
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

// isFiller reports whether r draws as blank space while counting as a
// printable character, which would let a name look empty.
func isFiller(r rune) bool {
	switch r {
	case 0x115F, 0x1160, // Hangul choseong and jungseong fillers
		0x3164, 0xFFA0, // Hangul filler, halfwidth Hangul filler
		0x2800,         // braille pattern blank
		0x17B4, 0x17B5, // Khmer inherent vowels
		0x180E: // Mongolian vowel separator
		return true
	}
	return false
}
