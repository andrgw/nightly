<p align="center">
  <img src="docs/screenshot.png" width="720" alt="nightly running in a terminal: a campfire in the corner, a study timer, a task list, and friends studying in the same room">
</p>

<h1 align="center">nightly</h1>

<p align="center">A little campfire for your terminal. Light it when you start studying.</p>

## What it does

- Keeps time while you study
- Holds a short list of what you're working on
- Grows the fire the longer you study each day
- Lets you study with friends: share a code and see each other's fires

## Install

1. Install Go from [go.dev/dl](https://go.dev/dl/).
2. Run:

   ```bash
   go install github.com/andrgw/nightly@latest
   ```

## Use

Run `nightly`.

- Type a task and press **Enter** to add it.
- Press **Enter** on the empty line to light the fire.
- To finish a task, pick it with the arrow keys and press **Enter** twice.
- To stop studying, pick the timer and press **Enter** twice.
- Press **Ctrl+C** to close nightly. The fire keeps burning until you come back and put it out.

Want to see the fire grow without waiting? Run `nightly --demo`.

## Study with friends

1. Type `/room` and press **Enter**. You'll get a code like `k7q2xm4p`.
2. Send the code to your friends.
3. They type `/join k7q2xm4p`.

Your friends see your fire and your timer. Your tasks stay private.
