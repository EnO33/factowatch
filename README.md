# factowatch

One screen showing the live state of local software factories running in Docker.
See [VISION.md](VISION.md) for the aim and [docs/SPEC.md](docs/SPEC.md) for the behaviour.

## Status

- [x] M0 Skeleton
- [x] M1 Orchestrator parser
- [x] M2 Docker client
- [x] M3 Discovery and state
- [x] M4 Page
- [x] M5 Demo mode
- [ ] M6 Generic protocol
- [ ] M7 Packaging
- [ ] M8 README
- [ ] M9 Showcase

## What works today

One page shows the factories of the local Docker daemon, a card each: state, step, detail,
duration and last error. Stuck, failed and waiting factories come first. It refreshes every 5 s
and follows the light or dark setting of the browser. The same list is available as JSON.
A container is listed if it has the label `factowatch.enable=true`, is named with `--watch`,
or its recent logs hold an orchestrator line (see [docs/SPEC.md](docs/SPEC.md)).
`--demo` shows one fake factory in each state, without reading Docker.
With the Go version named in `go.mod`, and access to the Docker socket (not needed for `--demo`):

```sh
go run ./cmd/factowatch                             # serves on 127.0.0.1:8080
# the page: open http://127.0.0.1:8080/ in a browser
curl http://127.0.0.1:8080/healthz                  # ok
curl http://127.0.0.1:8080/api/factories            # the factories and their state
go run ./cmd/factowatch --listen 127.0.0.1:9000     # another address
go run ./cmd/factowatch --docker-sock /path/to.sock # another socket
go run ./cmd/factowatch --watch my-container        # a factory by name, repeatable
go run ./cmd/factowatch --stuck-after 1h            # default 45m
go run ./cmd/factowatch --demo                      # fake factories, no Docker needed
```

The container labels `factowatch.name` and `factowatch.stuck-after` set the display name and
the delay of one factory. Requests whose `Host` is not `localhost` or a loopback address are refused.
