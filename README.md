# nightly

a tiny campfire for the corner of your terminal. light it when you sit down
to study, jot what you're working on underneath, and watch it grow as the
hours add up.

```
                  ''
                 ((),
              '.(())`
              , (()))
             .( (())),
         ' ` .(((())))
             ((((()))))
        ,--==\\,,.,//==--.
        '--==//...,\\==--'

             2h 20m 38s

- [x] read chapter 3
- [ ] problem set 4
- [ ] enter task here...

↑↓ select · ^c leave
```

it sits in the bottom-right corner, in warm reds, oranges and ambers, and
works on dark and light terminals.

## run

needs go 1.24+.

```bash
go run .
```

or install it as `nightly`:

```bash
go install .
```

to see the fire grow without waiting hours, try the demo. its clock runs 60×
fast and nothing is saved:

```bash
go run . --demo
```

## use

| key | does |
| --- | --- |
| type, then `↵` | add a task under the fire |
| `↵` on the empty task line | light the fire and start the clock |
| `↑` `↓` | move between the clock and your tasks |
| `↵` `↵` on a task | mark it done (press twice to confirm) |
| `⌫` `⌫` on a task | remove it |
| `↵` `↵` on the clock | put the fire out |
| `esc` | cancel, or clear what you typed |
| `ctrl+c` | leave. the fire keeps burning until you come back and put it out |

putting the fire out clears its tasks, so every fire starts fresh. tasks you
add while the fire is out carry into the next one.

## the fire grows

the more you study in a day, the bigger it gets: at 15m, 45m, 1h30m, 2h30m
and 4h. it throws sparks when it grows and when you finish a task. days roll
over at 4am, so a late night still counts toward the evening it started in.

## colors

nightly asks the terminal whether its background is dark or light and picks
a palette to match. if it guesses wrong, use `--light` or `--dark`, or set
`NIGHTLY_THEME=light` or `NIGHTLY_THEME=dark`. terminals without 24-bit color,
like macOS terminal.app, get the closest 256-color match.

## where things live

your fire, tasks and past sessions are saved to
`~/.local/state/nightly/state.json` (or `$XDG_STATE_HOME/nightly`, or
`$NIGHTLY_HOME`). only one nightly runs at a time, so two terminals can't
overwrite each other.

## coming next

rooms: share a code, see friends' fires and how long they've studied, and
keep your own tasks.

## development

```bash
go test ./...
```

`go run ./tools/firepreview > fire.html` writes an animated preview of the
fire at every size on dark and light backgrounds.
`NIGHTLY_PREVIEW=$PWD/ui.html go test ./internal/ui -run Preview` renders
whole screens the same way.
