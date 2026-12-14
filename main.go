// Command nightly is a small campfire for the corner of your terminal. Light
// it when you sit down to study, list what you're working on underneath,
// and watch it grow as the hours add up. Share a room code and friends see
// your fire and clock beside theirs.
package main

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime/debug"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/andrgw/nightly/internal/room"
	"github.com/andrgw/nightly/internal/study"
	"github.com/andrgw/nightly/internal/theme"
	"github.com/andrgw/nightly/internal/ui"
)

// demoSpeed is how much faster the clock runs in demo mode: a minute a
// second, so the fire reaches full size in about four minutes.
const demoSpeed = 60

// defaultServer is the room server used when none is configured. Builds
// can point somewhere else:
//
//	go build -ldflags "-X main.defaultServer=https://rooms.example.com"
var defaultServer = "https://nightly-rooms.onrender.com"

const usage = `nightly · a campfire for studying

usage:
  nightly [flags]              open your fire
  nightly join <code>          open it in a friend's room
  nightly leave                open it and leave your room
  nightly serve [--addr :8080] run a room server

keys:
  ↵        light the fire, add a task, or select one
  ↵ ↵      confirm: finish a task, or put the fire out
  ↑ ↓      move between the fire and your tasks
  ⌫ ⌫      remove a task
  esc      cancel
  ctrl+c   leave (the fire keeps burning until you put it out)

in the task line:
  /room           start a room and get a code to share
  /join <code>    join a friend's room
  /leave          leave the room
  /name <name>    change how you appear to your room
  /help           show commands and keys

flags:
`

type config struct {
	demo         bool
	th           theme.Theme
	server, name string
	join         string
	leave        bool
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "serve" {
		if err := serve(args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "nightly serve:", err)
			os.Exit(1)
		}
		return
	}

	fs := flag.NewFlagSet("nightly", flag.ExitOnError)
	demo := fs.Bool("demo", false, "try it with a clock that runs 60x fast; nothing is saved")
	light := fs.Bool("light", false, "use colors for a light terminal background")
	dark := fs.Bool("dark", false, "use colors for a dark terminal background")
	server := fs.String("server", "", "the room server to use (remembered)")
	name := fs.String("name", "", "how you appear to your room (remembered)")
	version := fs.Bool("version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	pos := parseAll(fs, args)
	if *version {
		fmt.Println("nightly", buildVersion())
		return
	}

	cfg := config{demo: *demo, server: *server, name: *name}
	switch {
	case len(pos) == 0:
	case pos[0] == "join" && len(pos) == 2:
		code, ok := room.NormalizeCode(pos[1])
		if !ok {
			fmt.Fprintf(os.Stderr, "nightly: %q doesn't look like a room code\n", pos[1])
			os.Exit(2)
		}
		cfg.join = code
	case pos[0] == "leave" && len(pos) == 1:
		cfg.leave = true
	default:
		fs.Usage()
		os.Exit(2)
	}
	// Terminals with only 256 colors get colors picked for them.
	cfg.th = pickTheme(*light, *dark).Fit(lipgloss.ColorProfile())

	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "nightly:", err)
		os.Exit(1)
	}
}

// buildVersion is the version go install recorded, or the commit a local
// build came from.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 7 {
			return "dev (" + s.Value[:7] + ")"
		}
	}
	return "dev"
}

// parseAll parses flags wherever they appear, so "nightly join abc123
// --name maya" works, and returns the other arguments in order.
func parseAll(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		fs.Parse(args)
		if fs.NArg() == 0 {
			return pos
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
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

func run(cfg config) error {
	st := &study.State{}
	var save func(*study.State) error
	// Wall time without the monotonic reading, which stops during sleep.
	now := func() time.Time { return time.Now().Round(0) }

	if cfg.demo {
		start := time.Now()
		now = func() time.Time { return start.Add(time.Since(start) * demoSpeed).Round(0) }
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

	// Remember room settings given on the command line.
	if cfg.server != "" {
		if err := room.CheckServer(cfg.server); err != nil {
			return err
		}
		st.Server = room.BaseURL(cfg.server)
	}
	if cfg.name != "" {
		st.Name = room.CleanName(cfg.name)
	}
	server := firstOf(os.Getenv("NIGHTLY_SERVER"), st.Server, defaultServer)
	if server != "" {
		if err := room.CheckServer(server); err != nil {
			return fmt.Errorf("room server: %w", err)
		}
	}
	if cfg.join != "" {
		st.Room, st.RoomServer = cfg.join, server
	}
	if cfg.leave {
		st.Room, st.RoomServer = "", ""
	}
	if save != nil && (cfg.server != "" || cfg.name != "" || cfg.join != "" || cfg.leave) {
		if err := save(st); err != nil {
			return err
		}
	}
	m := ui.New(ui.Options{
		State:  st,
		Save:   save,
		Now:    now,
		Theme:  cfg.th,
		Seed:   rand.Uint32(),
		Server: server,
		Demo:   cfg.demo,
	})
	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithReportFocus()).Run()
	if fm, ok := final.(ui.Model); ok {
		fm.Close()
	}
	// Save once more, so a save that failed during the session (a full
	// disk, say) isn't silently lost.
	if save != nil {
		if serr := save(st); serr != nil {
			return fmt.Errorf("couldn't save your fire: %w", serr)
		}
	}
	if err != nil {
		return err
	}

	if st.Lit() && !cfg.demo {
		warm := lipgloss.NewStyle().Foreground(cfg.th.Timer)
		fmt.Printf("the fire is still burning · %s\n", warm.Render(study.Format(st.Elapsed(now()))))
	}
	return nil
}

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return room.BaseURL(v)
		}
	}
	return ""
}
