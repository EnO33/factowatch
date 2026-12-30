# Contributing

Read [VISION.md](VISION.md) for what factowatch is and is not, and [docs/SPEC.md](docs/SPEC.md)
for how it behaves.

## Setup

You need Git and the Go version named in `go.mod`. No Docker is needed to run the tests or the
demo:

```sh
go run ./cmd/factowatch --demo   # then open http://127.0.0.1:8080/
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

- factowatch sends only GET requests to Docker.
- It listens on 127.0.0.1 by default and refuses a `Host` header that is not local.
- Log text is untrusted: the page renders it with `textContent`, never `innerHTML`.

## Pull requests

Branch from `main` and keep one change per pull request. Use conventional commits, with a plain
English sentence as the subject and the reason in the body. Write everything in English.

The pictures of the demo page in `docs/assets/` are screenshots of `--demo` in a 960 by 640
window. Take them again when the page changes.
