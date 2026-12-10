<p align="center">
  <img src="docs/nightly.svg" width="406" alt="nightly in a terminal: an ASCII campfire in a ring of rocks, a timer reading 2h 20m 38s, and a short task list">
</p>

<h1 align="center">nightly</h1>

<p align="center">A campfire for your terminal that burns while you study.</p>

<p align="center">
  <img src="https://img.shields.io/badge/go-1.24%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.24+">
</p>

nightly is a small terminal app for study sessions. Light the fire when you sit down, write your tasks under it, and watch the fire grow as you study through the day. Share a room code and your friends can see your fire and timer next to theirs.

## Features

- An animated ASCII campfire in the bottom-right corner of your terminal
- A timer for each session, shown as `2h 20m 38s`
- A task list for each fire
- A fire that grows with the time you study each day
- Rooms for studying with friends, joined with a six-letter code
- Colors for both dark and light terminals
- Your session survives closing the terminal

## Install

You need [Go](https://go.dev/dl/) 1.24 or newer.

```bash
go install github.com/andrgw/nightly@latest
```

Or build from source:

```bash
git clone https://github.com/andrgw/nightly.git
cd nightly
go build
./nightly
```

## Usage

```bash
nightly
```

Type a task and press Enter to add it. Press Enter on the empty line to light the fire and start the timer.

| Key | Action |
| --- | --- |
| Enter | Add a task, or light the fire when the line is empty |
| Enter twice | Finish the selected task, or put the fire out when the timer is selected |
| Up / Down | Move between the timer and your tasks |
| Backspace twice | Remove the selected task |
| Esc | Cancel |
| Ctrl+C | Quit. The fire keeps burning until you come back and put it out |

Putting the fire out saves the session and clears its tasks, so every fire starts fresh.

The fire gets bigger at 15 minutes, 45 minutes, 1.5 hours, 2.5 hours and 4 hours of study in a day. A new day starts at 4 am.

To see it grow without waiting, run the demo. Its clock runs 60 times faster and nothing is saved.

```bash
nightly --demo
```

## Study rooms

Type these in the task line:

| Command | Action |
| --- | --- |
| `/room` | Start a room and get a code to share |
| `/join <code>` | Join a friend's room |
| `/leave` | Leave the room |
| `/name <name>` | Change the name other people see |

You can also open nightly straight into a room:

```bash
nightly join k7q2xm
```

Everyone in the room shows up next to your fire with their own fire, their timer and how many of their tasks are done. The tasks themselves are never shared. nightly rejoins your last room the next time you open it.

## Running a server

Rooms go through a small server that is built into nightly. By default nightly uses `nightly-rooms.onrender.com`. To run your own:

```bash
nightly serve
```

It listens on `$PORT` if it is set, or `:8080` otherwise. Rooms are kept in memory only.

Then point nightly at it. The setting is saved for next time.

```bash
nightly --server rooms.example.com
```

### Render

This repository includes a [`render.yaml`](render.yaml) for running the server on Render's free plan. In the [Render dashboard](https://dashboard.render.com), choose **New > Blueprint** and select the repository. Free services sleep after 15 minutes without traffic, so the first person to connect after a quiet period waits about a minute.

## Configuration

| Flag | Description |
| --- | --- |
| `--demo` | Use a fast clock and save nothing |
| `--light`, `--dark` | Use the light or dark colors instead of detecting them |
| `--name <name>` | Set the name other people see in rooms |
| `--server <url>` | Set the room server |

| Environment variable | Description |
| --- | --- |
| `NIGHTLY_SERVER` | Room server to use |
| `NIGHTLY_THEME` | `light` or `dark` |
| `NIGHTLY_HOME` | Folder for saved data |

Sessions, tasks and settings are saved in `state.json` under `$NIGHTLY_HOME`, `$XDG_STATE_HOME/nightly` or `~/.local/state/nightly`, whichever is set first. On macOS and Linux only one copy of nightly runs at a time.

## Development

```bash
go test ./...
```

`go run ./tools/firepreview > fire.html` writes an animated preview of the fire at every size, on dark and light backgrounds. `go run ./tools/readmeart > docs/nightly.svg` redraws the image at the top of this file.
