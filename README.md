<p align="center">
  <img src="docs/screenshot.png" width="720" alt="nightly running in a terminal: a campfire in the corner, a study timer, a task list, and friends studying in the same room">
</p>

<h1 align="center">nightly</h1>

<p align="center">a little campfire for your terminal. light it when you start studying.</p>

<p align="center">
  <a href="https://github.com/andrgw/nightly/actions/workflows/ci.yml"><img src="https://github.com/andrgw/nightly/actions/workflows/ci.yml/badge.svg" alt="ci"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-mit-blue" alt="mit license"></a>
  <img src="https://img.shields.io/badge/go-1.24%2B-00ADD8?logo=go&logoColor=white" alt="go 1.24+">
</p>

## what it does

- keeps time while you study
- holds a short list of what you're working on
- grows the fire the longer you study each day
- lets you study with friends: share a code and see each other's fires

## install

1. install go from [go.dev/dl](https://go.dev/dl/).
2. run:

   ```bash
   go install github.com/andrgw/nightly@latest
   ```

## use

run `nightly`.

- type a task and press **enter** to add it.
- press **enter** on the empty line to light the fire.
- to finish a task, pick it with the arrow keys and press **enter** twice.
- to stop studying, pick the timer and press **enter** twice.
- press **ctrl+c** to close nightly. the fire keeps burning until you come back and put it out.

want to see the fire grow without waiting? run `nightly --demo`.

## study with friends

1. type `/name` and your name, like `/name maya`, so friends know it's you.
2. type `/room` and press **enter**. you'll get a code like `k7q2xm4p`.
3. send the code to your friends. they type `/join k7q2xm4p`.

your friends see your fire and your timer. your tasks stay private.

## contributing

bug reports, ideas and pull requests are welcome. see [contributing](CONTRIBUTING.md).

## license

[mit](LICENSE)
