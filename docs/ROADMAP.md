# Roadmap

One item, one PR. Tick the box in the PR that completes it.

- [x] **M0 Skeleton.** `go.mod`, `cmd/factowatch`, `/healthz`, flags, CI running gofmt, vet, test. Done when CI is green.
- [x] **M1 Orchestrator parser.** Pure package, every row of the table tested with a literal line. Done when the fold and `since` rules are covered.
- [x] **M2 Docker client.** List and logs over the unix socket, both stream formats. Done when tested against an `httptest` unix server.
- [x] **M3 Discovery and state.** Factory detection, stuck rule, `/api/factories`. Done when a fake Docker with two factories returns both.
- [x] **M4 Page.** Embedded page, ordering, light and dark, Host check. Done when a hostile log line shows as plain text.
- [x] **M5 Demo mode.** Done when `factowatch --demo` shows every state.
- [x] **M6 Generic protocol.** Done when documented in the README with a three line shell example.
- [x] **M7 Packaging.** Dockerfile, compose file publishing on 127.0.0.1 only. Done when `docker compose up` shows local factories.
- [x] **M8 README.** What it is, one command start, screenshot placeholder, protocol, socket warning. Done when a stranger can start it.
- [x] **M9a Showcase page.** SVG logo and banner (light and dark), README with a one line pitch, badges (CI, Go version, license), a screenshot of `--demo`, quickstart, protocol example and `CONTRIBUTING.md`. Done when the README shows what the tool does without scrolling.
- [x] **M9b Releases.** A release workflow publishing binaries and a container image on tags. Done when pushing a tag publishes both.
