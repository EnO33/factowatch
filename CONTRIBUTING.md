# Contributing

Read [VISION.md](VISION.md) for what factowatch is and is not, and [docs/SPEC.md](docs/SPEC.md)
for how it behaves.

## Setup

You need Git and the Go version named in `go.mod`. No Docker is needed to run the tests or the
demo:

```sh
go run ./cmd/factowatch --demo   # then open http://127.0.0.1:8090/
```

## Checks

Run these before opening a pull request:

```sh
test -z "$(gofmt -l .)"
go vet ./...
go test -race ./...
```

`-race` needs cgo and a C compiler.

## Code

- Go, standard library only: `go.mod` has no `require`. The page is plain HTML, CSS and JavaScript.
- Write the failing test first. Fake the Docker API with `httptest`, never use the real socket.
- Wrap errors with context and handle them once. No `panic`, no `recover`.
- Keep test coverage of `internal/` at 80% or more.

## Security

- factowatch only reads, unless `--allow-actions` is set. Its only writes are those of
  [docs/SPEC-interactive.md](docs/SPEC-interactive.md), behind the write middleware.
- It listens on 127.0.0.1 by default and refuses a `Host` header that is not local.
- Log text is untrusted: the page renders it with `textContent`, never `innerHTML`.

## Pull requests

Branch from `main` and keep one change per pull request. Use conventional commits, with a plain
English sentence as the subject and the reason in the body. Write everything in English.

## Releases

The owner releases by pushing a tag `vX.Y.Z` on `main`. The release workflow then publishes
Linux and macOS binaries with their checksums on GitHub, and an image for amd64 and arm64 on
`ghcr.io`. A tag such as `v1.0.0-rc.1` makes a pre-release and leaves `latest` alone. Pull
requests run the same builds (`scripts/release.sh`) and publish nothing.

The pictures of the demo page in `docs/assets/` are screenshots of `--demo` at a scale of 2:
`demo-light.png` and `demo-dark.png` in a 960 by 660 window, and `demo-actions.png` in a 1280 by
1000 one, with `--allow-actions` and the panel of `demo-waiting` open. Take them again when the
page changes.
