package text

import (
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"  maya\n\t r  ":                  "maya r",
		"maya\u00a0r":                     "maya r", // a no-break space is still a space
		"evil\x1b[2J\x1b]0;pwned\x07name": "evil[2J]0;pwnedname",
		"bad\u009b31mred":                 "bad31mred", // the one-byte CSI
		"\u202enigeb":                     "nigeb",     // right-to-left override
		"zero\u200bwidth":                 "zerowidth",
		"\u3164\u3164":                    "", // looks blank, so it is
		"\u2800":                          "",
		"e\u0301\u0301\u0301\u0301x":      "e\u0301\u0301x", // accents capped at two
		"\u0301\u0301":                    "",               // marks with nothing to sit on
	} {
		if got := Clean(in, 20); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Clean(strings.Repeat("x", 50), 20); len([]rune(got)) != 20 {
		t.Errorf("not cut to 20: %q", got)
	}
}
