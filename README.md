# factowatch

One screen showing the live state of local software factories running in Docker.
See [VISION.md](VISION.md) for the aim and [docs/SPEC.md](docs/SPEC.md) for the behaviour.

## Status

- [x] M0 Skeleton
- [x] M1 Orchestrator parser
- [x] M2 Docker client
- [ ] M3 Discovery and state
- [ ] M4 Page
- [ ] M5 Demo mode
- [ ] M6 Generic protocol
- [ ] M7 Packaging
- [ ] M8 README
- [ ] M9 Showcase

## What works today

The server starts and answers a health check. It does not show any factory yet.
With the Go version named in `go.mod`:

```sh
go run ./cmd/factowatch                           # serves on 127.0.0.1:8080
curl http://127.0.0.1:8080/healthz                # ok
go run ./cmd/factowatch --listen 127.0.0.1:9000   # another address
```
