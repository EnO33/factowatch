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
- [x] **M10 Fresh errors.** A warning or error shows its age and disappears once the same target progresses or a later agent or merge succeeds on it. Update `docs/SPEC.md`. Done when a table test covers each case.
- [x] **M11 Pipeline view.** Each card shows developer, reviewer, security, gates, merge with the current step highlighted. A step a factory never logs is not shown. Done when `--demo` shows it at every step, light and dark.
- [x] **M12 At a glance.** Summary header with counts, larger cards filling the width, tab title and favicon reflecting stuck or failed factories. Done when readable from two metres on a desktop screen and on a phone.
- [x] **M13 Links.** PR and issue numbers link to GitHub when the repository is known from the logs. Done when a log line cannot produce a link outside github.com.
- [x] **M14 Detail panel.** Panel, fragment URL, keyboard, phone layout, demo data. Done when every card opens and closes by mouse and keyboard.
- [x] **M13a Compact cards.** Smaller type and spacing so that six factories fit a 1080p screen without scrolling, a `Large` toggle keeps today's sizes for a wall screen, remembered per browser. The step name is not repeated under the pipeline, and no step is highlighted as running when the factory is idle: the last one is only marked. Done when `--demo` shows both sizes, light and dark.
- [x] **M13b Default port.** Publish on 127.0.0.1:8090 by default, the port being set by `FACTOWATCH_PORT`. Done when compose, README and specs agree.
- [x] **M15a Log stream.** SSE route and Docker follow, ANSI sequences removed, demo logs. Done when closing the event stream closes the fake Docker stream in a test.
- [x] **M15b Logs in the panel.** Filters, highlight, pause on scroll, 2000 lines at most. Done when closing the panel closes the stream.
- [x] **M15a Audit step.** Show `security-auditor` as a highlighted pipeline step between reviewer and gates, only for factories that run it. Done when a test covers a factory with and without the auditor.
- [x] **M15b Panel layout.** The open panel never hides a card: the grid reflows into the remaining width. Done when all cards stay visible with the panel open on desktop.
- [x] **M15c Dynamic agents.** No fixed list of agents: every agent named by the orchestrator lines or the generic `step` is a pipeline step. Known agents keep their order, unknown ones come first in order of appearance, `gates` and `merge` stay last. Names are validated and their number is capped. Update the Pipeline section of docs/SPEC.md. Done when a test with an `architect` agent shows it highlighted and a hostile name is ignored.
- [x] **M16a Timeline data.** Pure segment builder with table tests, route, totals. Done when a log starting mid step invents no time.
- [x] **M16b Timeline in the panel.** Horizontal bar, list and totals under the header of the card. Done when `--demo` shows them, light and dark, on desktop and phone.
- [x] **M17 Notifications and links.** Browser notifications and repository links. Done when a state change notifies once and a hostile repo value gives no link.
- [x] **M18 Write protection.** `--allow-actions`, token, Origin, Host, content type, security headers. No action yet, one test route behind the middleware. Done when each missing condition is a tested 403 and the route is 404 without the flag.
- [x] **M19a Container actions, server.** Five typed Docker calls, routes, audit lines, demo state. Done when a fake Docker receives only these calls, and only for detected factories.
- [x] **M19b Container actions in the panel.** Buttons valid for the container state, confirmations, the last 20 audit lines in the panel. Done when `--demo` runs each action from the page after a confirmation.
- [x] **M20 GitHub client.** Standard library only, repository allow list, token per owner, errors without secrets. Done when a repository outside the list sends no request, tested with `httptest`.
- [x] **M21a Factory pause and resume, server.** Halt issue, `--repo`, routes, demo state. Done when pause then resume leaves no open halt issue in the fake.
- [x] **M21b Factory pause and resume in the panel.** Buttons presented before the container ones, confirmations, the page says so. Done when `--demo` pauses and resumes a factory from the page.
- [x] **M22a Retry a blocked PR, server.** Comments, comment post, label swap, routes, demo state. Done when the posted body equals the typed text and an empty text is refused.
- [x] **M22b Retry a blocked PR in the panel.** Comments view, decision field, confirmation. Done when `--demo` retries a pull request from the page, and a refresh keeps the typed text.
- [x] **M23 Deployment and docs.** Compose stays read only by default and documents the opt in, `.env.example`, README section with token rights and risks, screenshot of `--demo`. Done when a stranger can enable actions from the README alone.
- [x] **M24 Hardening.** Read the whole diff of M14 to M23 against this spec, fix gaps, add fuzz tests for the log parser and the frame decoder. Done when each rule of the protection section names its test in the PR.
