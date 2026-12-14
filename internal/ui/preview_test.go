package ui

import (
	"fmt"
	"html"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/andrgw/nightly/internal/room"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
)

// TestWritePreview renders a few screens to an HTML page for eyeballing the
// design on dark and light backgrounds. It only runs when NIGHTLY_PREVIEW
// names the output file:
//
//	NIGHTLY_PREVIEW=/tmp/ui.html go test ./internal/ui -run Preview
//
// Add NIGHTLY_COLORS=256 to see what terminals with only 256 colors show.
func TestWritePreview(t *testing.T) {
	out := os.Getenv("NIGHTLY_PREVIEW")
	if out == "" {
		t.Skip("set NIGHTLY_PREVIEW to write the preview")
	}
	lipgloss.SetColorProfile(previewProfile())

	type scene struct {
		name string
		w, h int
		make func(th theme.Theme) Model
	}
	base := time.Date(2026, 12, 9, 21, 0, 0, 0, time.Local)
	clock := func(d time.Duration) func() time.Time {
		return func() time.Time { return base.Add(d) }
	}
	scenes := []scene{
		{"first run", 80, 28, func(th theme.Theme) Model {
			return New(Options{Theme: th, Now: clock(0), Seed: 1})
		}},
		{"planning, typing", 80, 28, func(th theme.Theme) Model {
			st := &study.State{}
			st.AddTask("read chapter 3")
			m := New(Options{State: st, Theme: th, Now: clock(0), Seed: 1})
			return keys(m, "problem set 4")
		}},
		{"lit 20m, confirming a task", 80, 28, func(th theme.Theme) Model {
			st := &study.State{LitAt: base}
			st.AddTask("read chapter 3")
			st.AddTask("problem set 4 (questions 1 through 12, show work)")
			st.AddTask("flashcards")
			st.SetDone(0, true, base)
			m := settle(New(Options{State: st, Theme: th, Now: clock(20*time.Minute + 38*time.Second), Seed: 2}), 40)
			m.cursor = 1
			return press(m, tea.KeyEnter)
		}},
		{"roaring, 2h20m + earlier today", 80, 28, func(th theme.Theme) Model {
			st := &study.State{LitAt: base, History: []study.Session{{Start: base.Add(-5 * time.Hour), End: base.Add(-3 * time.Hour)}}}
			st.AddTask("essay outline")
			st.SetDone(0, true, base)
			st.AddTask("lab report")
			return settle(New(Options{State: st, Theme: th, Now: clock(2*time.Hour + 20*time.Minute + 38*time.Second), Seed: 3}), 60)
		}},
		{"put out?", 80, 28, func(th theme.Theme) Model {
			st := &study.State{LitAt: base}
			st.AddTask("essay outline")
			m := settle(New(Options{State: st, Theme: th, Now: clock(50 * time.Minute), Seed: 4}), 40)
			m = press(m, tea.KeyUp)
			m = press(m, tea.KeyUp)
			return press(m, tea.KeyEnter)
		}},
		{"just put out", 80, 28, func(th theme.Theme) Model {
			st := &study.State{LitAt: base}
			st.AddTask("essay outline")
			st.SetDone(0, true, base)
			m := settle(New(Options{State: st, Theme: th, Now: clock(95 * time.Minute), Seed: 5}), 40)
			m = press(m, tea.KeyUp, tea.KeyUp, tea.KeyEnter, tea.KeyEnter)
			return settle(m, 30)
		}},
		{"in a room", 110, 30, roomScene(clock)},
		{"in a room, narrow", 64, 34, roomScene(clock)},
		{"small pane", 44, 16, func(th theme.Theme) Model {
			st := &study.State{LitAt: base}
			for _, s := range []string{"one", "two", "three", "four", "five", "six"} {
				st.AddTask(s)
			}
			return settle(New(Options{State: st, Theme: th, Now: clock(70 * time.Minute), Seed: 6}), 40)
		}},
	}

	var b strings.Builder
	b.WriteString(previewHead)
	for _, sc := range scenes {
		fmt.Fprintf(&b, "<section><h2>%s · %d×%d</h2><div class=row>", html.EscapeString(sc.name), sc.w, sc.h)
		for _, th := range []theme.Theme{theme.Dark.Fit(previewProfile()), theme.Light.Fit(previewProfile())} {
			m := sc.make(th)
			nm, _ := m.Update(tea.WindowSizeMsg{Width: sc.w, Height: sc.h})
			view := nm.(Model).View()
			class, fg, bg := "light", "#2a2522", "#fbfaf8"
			if th.Dark {
				class, fg, bg = "dark", "#e6e1dc", "#141110"
			}
			fmt.Fprintf(&b, "<pre class=%s style='width:%dch;height:%dlh'>%s</pre>", class, sc.w, sc.h, ansiToHTML(view, fg, bg))
		}
		b.WriteString("</div></section>")
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func roomScene(clock func(time.Duration) func() time.Time) func(theme.Theme) Model {
	return func(th theme.Theme) Model {
		base := clock(0)()
		st := &study.State{LitAt: base, Room: "k7q2xm4p", RoomServer: "http://rooms.test", Key: room.NewKey()}
		st.AddTask("essay outline")
		st.AddTask("lab report")
		st.SetDone(0, true, base)
		m := New(Options{State: st, Theme: th, Now: clock(80 * time.Minute), Seed: 8, Server: "http://rooms.test",
			Dial: func(_, code string, _ room.Presence) RoomConn {
				return &fakeConn{code: code, updates: make(chan room.Update, 1), left: make(chan struct{})}
			}})
		m = settle(m, 40)
		snap := &room.Snapshot{Code: "k7q2xm4p", Members: []room.Member{
			{ID: room.PublicID(room.RoomKey(st.Key, "http://rooms.test", "k7q2xm4p")), Name: "andy", Lit: true},
			{ID: "bbbbbbbbbbbbbbbb", Name: "maya", Lit: true, ElapsedMS: (2*time.Hour + 4*time.Minute).Milliseconds(), Level: 5, Done: 2, Total: 5},
			{ID: "cccccccccccccccc", Name: "leo", Lit: true, ElapsedMS: (23 * time.Minute).Milliseconds(), Level: 2, Total: 3},
			{ID: "dddddddddddddddd", Name: "sam"},
		}}
		nm, _ := m.Update(roomMsg{conn: m.conn, u: room.Update{Status: room.Live, Snapshot: snap, At: time.Now()}, ok: true})
		return nm.(Model)
	}
}

// settle runs the animation for n frames so the fire reaches its size.
func settle(m Model, n int) Model {
	for i := 0; i < n; i++ {
		m.advance(m.lastTick.Add(frameInterval))
	}
	return m
}

func press(m Model, ks ...tea.KeyType) Model {
	for _, k := range ks {
		nm, _ := m.Update(tea.KeyMsg{Type: k})
		m = nm.(Model)
	}
	return m
}

func keys(m Model, s string) Model {
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return nm.(Model)
}

const previewHead = `<!doctype html><meta charset=utf-8><title>nightly preview</title>
<style>
body{margin:0;padding:8px;background:#777;font:7.5px/1.25 Menlo,monospace;color:#eee}
h2{font:inherit;margin:14px 0 6px}
.row{display:flex;gap:12px;flex-wrap:wrap}
pre{margin:0;font:inherit;line-height:1.25;overflow:hidden;border-radius:6px;box-sizing:content-box;padding:6px}
.dark{background:#141110;color:#e6e1dc}.light{background:#fbfaf8;color:#2a2522}
</style>`

// ansiToHTML converts the SGR sequences lipgloss emits into spans.
// previewProfile is the color profile previews draw with: full color, or
// NIGHTLY_COLORS=256 for the 256 colors some terminals stop at.
func previewProfile() termenv.Profile {
	if os.Getenv("NIGHTLY_COLORS") == "256" {
		return termenv.ANSI256
	}
	return termenv.TrueColor
}

// xterm is how xterm color number n looks, for n from 16 to 255.
func xterm(n int) string {
	if n < 16 || n > 255 {
		return ""
	}
	if n >= 232 {
		v := 8 + 10*(n-232)
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	level := func(i int) int {
		if i == 0 {
			return 0
		}
		return 55 + 40*i
	}
	n -= 16
	return fmt.Sprintf("#%02x%02x%02x", level(n/36), level(n/6%6), level(n%6))
}

func ansiToHTML(s, defFG, defBG string) string {
	var b strings.Builder
	var fg string
	var bold, faint, strike, under, rev bool
	open := false
	flush := func() {
		if open {
			b.WriteString("</span>")
			open = false
		}
	}
	start := func() {
		f, bg := fg, ""
		if rev {
			f, bg = defBG, fg
			if bg == "" {
				bg = defFG
			}
		}
		var css []string
		if f != "" {
			css = append(css, "color:"+f)
		}
		if bg != "" {
			css = append(css, "background:"+bg)
		}
		if bold {
			css = append(css, "font-weight:bold")
		}
		if faint {
			css = append(css, "opacity:.6")
		}
		var deco []string
		if strike {
			deco = append(deco, "line-through")
		}
		if under {
			deco = append(deco, "underline")
		}
		if len(deco) > 0 {
			css = append(css, "text-decoration:"+strings.Join(deco, " "))
		}
		if len(css) > 0 {
			b.WriteString("<span style='" + strings.Join(css, ";") + "'>")
			open = true
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == 0x1b && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && rs[j] != 'm' {
				j++
			}
			params := strings.Split(string(rs[i+2:j]), ";")
			for k := 0; k < len(params); k++ {
				switch params[k] {
				case "", "0":
					fg, bold, faint, strike, under, rev = "", false, false, false, false, false
				case "1":
					bold = true
				case "2":
					faint = true
				case "4":
					under = true
				case "7":
					rev = true
				case "9":
					strike = true
				case "22":
					bold, faint = false, false
				case "24":
					under = false
				case "27":
					rev = false
				case "29":
					strike = false
				case "39":
					fg = ""
				case "38":
					switch {
					case k+4 < len(params) && params[k+1] == "2":
						r, _ := strconv.Atoi(params[k+2])
						g, _ := strconv.Atoi(params[k+3])
						bl, _ := strconv.Atoi(params[k+4])
						fg = fmt.Sprintf("#%02x%02x%02x", r, g, bl)
						k += 4
					case k+2 < len(params) && params[k+1] == "5":
						n, _ := strconv.Atoi(params[k+2])
						fg = xterm(n)
						k += 2
					}
				}
			}
			flush()
			start()
			i = j
			continue
		}
		b.WriteString(html.EscapeString(string(rs[i])))
	}
	flush()
	return b.String()
}

// TestWriteScreenshot renders the README screenshot: nightly's real screen
// at 82x30, in a dark terminal window, as an HTML page. Headless Chrome turns
// it into the PNG:
//
//	NIGHTLY_SCREENSHOT=/tmp/shot.html go test ./internal/ui -run Screenshot -v
//
// The test logs the Chrome command to run.
func TestWriteScreenshot(t *testing.T) {
	out := os.Getenv("NIGHTLY_SCREENSHOT")
	if out == "" {
		t.Skip("set NIGHTLY_SCREENSHOT to write the screenshot page")
	}
	lipgloss.SetColorProfile(previewProfile())
	const cols, rows = 82, 30
	base := time.Date(2026, 12, 9, 21, 0, 0, 0, time.Local)
	st := &study.State{
		LitAt:      base,
		Room:       "k7q2xm4p",
		RoomServer: "http://rooms.test",
		Key:        room.NewKey(),
		History:    []study.Session{{Start: base.Add(-2 * time.Hour), End: base.Add(-90 * time.Minute)}},
	}
	st.AddTask("read chapter 3")
	st.AddTask("problem set 4")
	st.AddTask("flashcards")
	st.SetDone(0, true, base)
	m := New(Options{State: st, Theme: theme.Dark.Fit(previewProfile()), Seed: 21, Server: "http://rooms.test",
		Now: func() time.Time { return base.Add(2*time.Hour + 20*time.Minute + 38*time.Second) },
		Dial: func(_, code string, _ room.Presence) RoomConn {
			return &fakeConn{code: code, updates: make(chan room.Update, 1), left: make(chan struct{})}
		}})
	m = settle(m, 60)
	snap := &room.Snapshot{Code: "k7q2xm4p", Members: []room.Member{
		{ID: room.PublicID(room.RoomKey(st.Key, "http://rooms.test", "k7q2xm4p")), Name: "andrew", Lit: true},
		{ID: "bbbbbbbbbbbbbbbb", Name: "maya", Lit: true, ElapsedMS: (72 * time.Minute).Milliseconds(), Level: 4, Done: 2, Total: 5},
		{ID: "cccccccccccccccc", Name: "leo", Lit: true, ElapsedMS: (38 * time.Minute).Milliseconds(), Level: 2, Done: 1, Total: 3},
		{ID: "dddddddddddddddd", Name: "sam"},
	}}
	nm, _ := m.Update(roomMsg{conn: m.conn, u: room.Update{Status: room.Live, Snapshot: snap, At: time.Now()}, ok: true})
	nm, _ = nm.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	view := nm.(Model).View()

	const (
		margin, bar, padX, padY = 28, 30, 18, 14
		charW, lineH            = 8.43, 17.0
	)
	w := int(math.Ceil(2*margin + 2*padX + cols*charW))
	h := int(math.Ceil(2*margin + bar + 2*padY + rows*lineH))
	page := fmt.Sprintf(`<!doctype html><meta charset=utf-8>
<style>
html,body{margin:0;background:transparent}
.win{display:inline-block;margin:%dpx;border-radius:12px;overflow:hidden;background:#0c0c0c;
  box-shadow:0 20px 50px rgba(0,0,0,.35),0 0 0 1px rgba(255,255,255,.07)}
.bar{height:%dpx;background:#1f1f1f;display:flex;align-items:center;gap:8px;padding-left:14px}
.dot{width:12px;height:12px;border-radius:50%%}
pre{margin:0;padding:%dpx %dpx;font:14px/%.0fpx Menlo,monospace;color:#e6e1dc;width:%.0fpx;height:%.0fpx;overflow:hidden}
</style>
<div class=win><div class=bar><span class=dot style="background:#ff5f57"></span><span class=dot style="background:#febc2e"></span><span class=dot style="background:#28c840"></span></div><pre>%s</pre></div>`,
		margin, bar, padY, padX, lineH, cols*charW, rows*lineH, ansiToHTML(view, "#e6e1dc", "#0c0c0c"))
	if err := os.WriteFile(out, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf(`chrome: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=2 --default-background-color=00000000 --window-size=%d,%d --screenshot=docs/screenshot.png file://%s`, w, h, out)
}
