// Command nightly is a small campfire for the corner of your terminal. Light
// it when you sit down to study, list what you're working on underneath,
// and watch it grow as the hours add up.
package main

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
	"github.com/andrgw/nightly/internal/ui"
)

// demoSpeed is how much faster the clock runs in demo mode: a minute a
// second, so the fire reaches full size in about four minutes.
const demoSpeed = 60

func main() {
	demo := flag.Bool("demo", false, "try it with a clock that runs 60x fast; nothing is saved")
	light := flag.Bool("light", false, "use colors for a light terminal background")
	dark := flag.Bool("dark", false, "use colors for a dark terminal background")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), `nightly · a campfire for studying

usage: nightly [--demo] [--light | --dark]

  ↵        light the fire, add a task, or select one
  ↵ ↵      confirm: finish a task, or put the fire out
  ↑ ↓      move between the fire and your tasks
  ⌫ ⌫      remove a task
  esc      cancel
  ctrl+c   leave (the fire keeps burning until you put it out)

flags:
`)
		flag.PrintDefaults()
	}
	flag.Parse()

	if err := run(*demo, pickTheme(*light, *dark)); err != nil {
		fmt.Fprintln(os.Stderr, "nightly:", err)
		os.Exit(1)
	}
}

// pickTheme chooses colors from the flags, then $NIGHTLY_THEME, then by
// asking the terminal what its background looks like.
func pickTheme(light, dark bool) theme.Theme {
	switch {
	case light:
		return theme.Light
	case dark:
		return theme.Dark
	}
	switch strings.ToLower(os.Getenv("NIGHTLY_THEME")) {
	case "light":
		return theme.Light
	case "dark":
		return theme.Dark
	}
	// Ask before Bubble Tea takes over the terminal's input, or the reply
	// gets lost.
	return theme.For(lipgloss.HasDarkBackground())
}

func run(demo bool, th theme.Theme) error {
	st := &study.State{}
	var save func(*study.State) error
	now := time.Now

	if demo {
		start := time.Now()
		now = func() time.Time { return start.Add(time.Since(start) * demoSpeed) }
	} else {
		dir, err := study.DefaultDir()
		if err != nil {
			return err
		}
		store, loaded, err := study.Open(dir)
		if errors.Is(err, study.ErrBusy) {
			return errors.New("the fire is already burning in another terminal")
		}
		if err != nil {
			return err
		}
		defer store.Close()
		st, save = loaded, store.Save
	}

	m := ui.New(ui.Options{
		State: st,
		Save:  save,
		Now:   now,
		Theme: th,
		Seed:  rand.Uint32(),
	})
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		return err
	}

	if st.Lit() && !demo {
		warm := lipgloss.NewStyle().Foreground(th.Timer)
		fmt.Printf("the fire is still burning · %s\n", warm.Render(study.Format(st.Elapsed(now()))))
	}
	return nil
}
