# contributing

thanks for wanting to help.

- found a bug or have an idea? [open an issue](https://github.com/andrgw/nightly/issues/new/choose).
- want to change something? fork the repo, make your change and open a pull request.

before you open a pull request, make sure the tests pass:

```bash
go test ./...
```

small, focused changes are easiest to review. if you're changing how the fire looks, `go run ./tools/firepreview > fire.html` shows it at every size on dark and light backgrounds.
