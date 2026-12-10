package ui

import "strings"

// helpCommands and helpKeys are what /help lists.
var (
	helpCommands = [][2]string{
		{"/room", "start a room to share"},
		{"/join <code>", "join a friend's room"},
		{"/leave", "leave the room"},
		{"/name <name>", "change your name"},
		{"/help", "show this list"},
	}
	helpKeys = [][2]string{
		{"↵", "add a task, or light the fire"},
		{"↵ ↵", "mark done, or put the fire out"},
		{"⌫ ⌫", "remove a task"},
		{"↑ ↓", "move between the fire and tasks"},
		{"esc", "cancel"},
		{"ctrl+c", "close (the fire keeps burning)"},
	}
)

// helpLines lists the commands and keys, each with a few words on what it
// does.
func (m Model) helpLines(cw int) []string {
	section := func(title string, rows [][2]string, width int) []string {
		lines := []string{m.sty.prompt.Render(title)}
		for _, r := range rows {
			gap := strings.Repeat(" ", max(1, width-len([]rune(r[0]))))
			lines = append(lines, "  "+m.sty.accent.Render(r[0])+gap+m.sty.dim.Render(r[1]))
		}
		return lines
	}
	lines := section("commands", helpCommands, 15)
	lines = append(lines, "")
	lines = append(lines, section("keys", helpKeys, 9)...)
	return append(lines, "", m.sty.faint.Render("any key to close"))
}
