package study

import (
	"fmt"
	"strings"
	"time"
)

var units = []struct {
	secs   int64
	suffix string
	pad    bool // zero-pad to two digits when not the leading unit
}{
	{365 * 24 * 3600, "y", false},
	{24 * 3600, "d", false},
	{3600, "h", true},
	{60, "m", true},
	{1, "s", true},
}

// Format writes a duration as a running clock, from the largest unit that
// is not zero down to seconds: "38s", "4m 05s", "2h 20m 38s", "1d 03h 00m
// 12s". Units after the first are zero-padded so the clock keeps its width
// as it ticks.
func Format(d time.Duration) string {
	return format(d, 0)
}

// FormatShort is Format without seconds once a minute has passed: "38s",
// "45m", "3h 12m".
func FormatShort(d time.Duration) string {
	if d < time.Minute {
		return format(d, 0)
	}
	return format(d, 1)
}

func format(d time.Duration, drop int) string {
	secs := max(int64(d/time.Second), 0)
	us := units[:len(units)-drop]
	var parts []string
	for i, u := range us {
		v := secs / u.secs
		secs %= u.secs
		if len(parts) == 0 && v == 0 && i < len(us)-1 {
			continue
		}
		if len(parts) > 0 && u.pad {
			parts = append(parts, fmt.Sprintf("%02d%s", v, u.suffix))
		} else {
			parts = append(parts, fmt.Sprintf("%d%s", v, u.suffix))
		}
	}
	return strings.Join(parts, " ")
}
