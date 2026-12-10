# nightly

a tiny campfire for the corner of your terminal. light it when you sit down
to study, jot what you're working on underneath, and watch it grow as the
hours add up.

```
                      .

          .       .        '  '      .
                 .  .
                '   ()
               ,( `((()/(     .     '
              .() `(()|))))    .
         (__),`(())(((|)()))) ,__)  .
  .--.    ~==(@)=-:**:**::-=(@)==~   .-.
 (____)  .-^-.  ,--.    .---.  .-.  (___)
 '      (_____)(____)~=(_____)(___)    `
   .   '                       ,   .  .

                2h 20m 38s

- [x] read chapter 3
- [ ] problem set 4
- [ ] enter task here...

↑↓ select · ^c leave
```

it sits in the bottom-right corner: a loose fire in a ring of rocks, embers
drifting off to the sides, the near rocks warming in its light. it's drawn in
reds, oranges and ambers and works on dark and light terminals.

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
| `/room`, `/join <code>`, `/leave`, `/name <name>` | typed in the task line: study with friends |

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

your fire, tasks, past sessions and room settings are saved to
`~/.local/state/nightly/state.json` (or `$XDG_STATE_HOME/nightly`, or
`$NIGHTLY_HOME`). on macos and linux only one nightly runs at a time, so two
terminals can't overwrite each other.

## study together

type `/room` in the task line to start a room. you get a six-letter code to
share; friends join with `/join <code>`, or start with `nightly join <code>`.

everyone in the room shows up beside your fire with their own little fire,
their clock and how many of their tasks are done. the tasks themselves stay
private. `/name <name>` changes how you appear (it starts as your username),
and `/leave` leaves. otherwise you're back in the room the next time you open
nightly.

### the room server

rooms go through a small server that's built into nightly. run it anywhere
your friends can reach:

```bash
nightly serve
```

it listens on `$PORT` if that's set, else `:8080`, so it runs as-is on most
hosts. rooms live in memory and disappear when everyone leaves; nothing is
stored. then point nightly at it once (it's remembered):

```bash
nightly --server rooms.example.com
```

or set `NIGHTLY_SERVER`. to hand out a build with your server already set:

```bash
go build -ldflags "-X main.defaultServer=https://rooms.example.com"
```

#### on render, for free

`render.yaml` sets the server up as a free render web service:

1. push this repo to github.
2. in the [render dashboard](https://dashboard.render.com), choose new →
   blueprint and pick the repo. render reads `render.yaml` and creates a
   service called `nightly-rooms`.
3. once it's live, point nightly at its address, something like
   `nightly --server nightly-rooms.onrender.com`.

free services sleep after 15 minutes without traffic. nightly keeps it awake
while anyone's in a room; the first person after a quiet spell waits about a
minute while it wakes up.

## development

```bash
go test ./...
```

`go run ./tools/firepreview > fire.html` writes an animated preview of the
fire at every size on dark and light backgrounds.
`NIGHTLY_PREVIEW=$PWD/ui.html go test ./internal/ui -run Preview` renders
whole screens the same way.
