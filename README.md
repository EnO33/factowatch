<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/banner-dark.svg">
    <img alt="factowatch" src="docs/assets/banner-light.svg" width="560">
  </picture>
</h1>

**One screen for what each local software factory is doing, since when, and whether it needs you.**

[![CI](https://github.com/EnO33/factowatch/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/EnO33/factowatch/actions/workflows/ci.yml)
[![Go 1.27.5](https://img.shields.io/badge/Go-1.27.5-00ADD8)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/demo-dark.png">
  <img alt="The factowatch page in demo mode: a card per factory with its state, step and duration, stuck, failed and waiting first" src="docs/assets/demo-light.png" width="960">
</picture>

A green container says nothing about a factory that has not moved for forty minutes.
A software factory here is a container that works on its own, such as a loop of coding agents,
and logs its steps. factowatch only reads, unless you [turn the actions on](#actions).
See [VISION.md](VISION.md) for the aim, [docs/SPEC.md](docs/SPEC.md) for the behaviour and
[CONTRIBUTING.md](CONTRIBUTING.md) to change it.

## Quick start

**Warning: the Docker socket grants control of the host.** The command below mounts
`/var/run/docker.sock` into the factowatch container, which runs as root. factowatch only sends
GET requests unless actions are turned on, but run it only if you trust the code you build.

You need Git and Docker with Compose 2.24.0 or newer:

```sh
git clone https://github.com/EnO33/factowatch.git
cd factowatch
docker compose up -d --build
```

Then open http://127.0.0.1:8090/. "No factory found." means that no container is recognised yet:
see [which containers are listed](#what-works-today) and
[how to report from any factory](#report-from-any-factory).
`docker compose down` stops it. Until then it also restarts with Docker.

To publish on another port, set `FACTOWATCH_PORT`, in the environment or in a `.env` file next to
`compose.yaml`:

```sh
FACTOWATCH_PORT=9000 docker compose up -d
```

The port is published on 127.0.0.1 only. Keep it so: the page has no authentication and shows
text from your logs. With a Docker Engine older than 28.0.0, hosts on the same network segment
can still reach such a port ([moby/moby#45610](https://github.com/moby/moby/issues/45610)).

To look around without Docker, with Git and the Go version named in `go.mod`, run this in the
clone and open the same address:

```sh
go run ./cmd/factowatch --demo   # one fake factory in each state
```

## Actions

Off by default. Once on, the panel of a factory can pause, unpause, restart, stop and start its
container. For a factory of a GitHub repository you list, it can also pause and resume the factory
and retry a blocked pull request.

<img alt="The panel of a waiting factory in demo mode, with its factory, container and retry actions" src="docs/assets/demo-actions.png" width="960">

### Risks

- factowatch has no login. Whatever can load the page can use the actions: every user and program
  of this machine, and anyone you forward the port to. Never publish it beyond 127.0.0.1.
- With the actions on, factowatch writes to Docker and, with a token, to GitHub under your name.
  Stopping or restarting a working factory can leave uncommitted files.
- A token in `factowatch.env` is in clear text in that file and in the environment of the
  container, where anyone allowed to use Docker can read it (`docker inspect`), a factory that
  mounts the socket included. Give it only the rights below and an expiry date.

### Turn them on

For the container buttons alone, write this line in a new file `factowatch.env`, next to
`compose.yaml`:

```sh
FACTOWATCH_ALLOW_ACTIONS=1
```

For the GitHub actions too, create a
[fine-grained token](https://github.com/settings/personal-access-tokens/new):

- Resource owner: the user or organization that owns the repositories. An organization may have
  to approve the token before it works.
- Repository access: only select repositories, those of your factories.
- Repository permissions: **Issues: Read and write** and **Pull requests: Read and write**.
  GitHub adds read access to Metadata. Nothing else.

Your account needs push access to the repositories, or GitHub ignores the labels factowatch sets.
Then add to `factowatch.env`:

```sh
FACTOWATCH_REPOS=my-org/my-repo,my-org/other-repo
FACTOWATCH_GITHUB_TOKEN_MY_ORG=github_pat_...
```

The token variable ends with the owner of the repositories in upper case, `-` becoming `_`. Add
one line per owner. Keep the file to yourself (`chmod 600 factowatch.env`); Git ignores it. Then,
here and after each change of the file:

```sh
docker compose up -d --build
```

Open a factory: its buttons are in the panel, and each asks for a confirmation. The GitHub ones
show when the repository of the factory is one you listed and its owner has a token. factowatch
takes that repository from the label `factowatch.repo` of the container, else from the
orchestrator log. `Pause factory` opens an issue labelled `factory:halt`: it only pauses a factory
that stops on such an issue. `Retry` shows on a factory `waiting` on a pull request labelled
`status:blocked` or `blocked`.

If factowatch does not answer, `docker compose logs` says why. To turn the actions off, delete
`factowatch.env` and run `docker compose up -d`.

Without Compose, factowatch reads the same variables from its environment; it does not read the
file itself.

## What works today

One page shows the factories of the local Docker daemon, a card each: state, step, detail,
duration and last error. The error shows its age and disappears once its pull request or step
progresses ([rules](docs/SPEC.md#errors-and-warnings)). Stuck, failed and waiting factories
come first. Above the cards, the page counts the factories in each state. The title of the
browser tab and its icon tell when factories are stuck or failed. A card also shows the steps of
the pipeline its log has named: any agent, then developer, reviewer, security, security-auditor,
gates and merge, with the current one highlighted, or only marked when the factory is idle ([rules](docs/SPEC.md#pipeline)).
The page is compact; the `Large` box gives larger sizes for a wall screen and the browser
remembers it ([sizes](docs/SPEC.md#sizes)). It refreshes every 5 s and follows the light or
dark setting of the browser. When the repository is known, from the label `factowatch.repo` or the orchestrator log, the `#N` of
pull requests and issues on a card link to GitHub ([rules](docs/SPEC.md#links)).
The `Notify me` button turns on browser notifications, after the browser has asked for permission:
one when a factory enters `waiting`, `failed` or `stuck` while the page is open, and a click on it
opens that factory. The browser remembers the choice. Most mobile browsers cannot show them.
A click on a card, or Enter on its name, opens a panel with that card. In a window at least 60rem
wide (960 px by default) the panel sits beside the cards, which reflow into the remaining width, and
another card can be opened without closing it. Narrower, it covers the page. Escape or the Close button closes it, and the address (`#factory=<container>`)
reopens it after a reload.
The panel also follows the log of the factory: errors and warnings stand out, `All`, `Steps` and
`Problems` filter the lines, scrolling up stops the auto scroll until resumed, and at most 2000
lines are kept. Closing the panel closes the stream.
The same list is available as JSON.
So is the timeline of one listed factory, over the last 24 hours or `since` a given time: what it did
and when (agent, gates, waiting, paused, failed, idle), with the time working, the time waiting for
you and the pull requests merged and sent back. It starts at the first line that says what the
factory does, and reads at most the last 10000 lines,
fewer when they exceed 16 MiB. The panel shows the last 24 hours of it under the card: totals, a
horizontal bar and the list of what happened, newest first.
The log of one listed factory can be followed as Server-Sent Events, its last 200 lines then each
new one, with ANSI escape sequences removed.
A container is listed if it has the label `factowatch.enable=true`, is named with `--watch`,
or its recent logs hold a line of the orchestrator or of the generic protocol
(see [docs/SPEC.md](docs/SPEC.md)).
`--demo` shows one fake factory in each state, without reading Docker.
`--allow-actions`, or `FACTOWATCH_ALLOW_ACTIONS=1`, turns on five actions on the container of a
listed factory: `pause`, `unpause`, `restart`, `stop` and `start`
([rules](docs/SPEC-interactive.md#container-actions)). The panel of a factory then shows the
buttons that apply to the state of its container, asks for a confirmation before each action and
lists the last 20 actions since factowatch started. The buttons send
`POST /api/factories/NAME/actions/ACTION` requests that must pass the
[protection](docs/SPEC-interactive.md#request-protection), with the token the page holds, and each
one is logged. A paused container shows as `paused`.
With `--allow-actions`, a factory can also be paused and resumed through its GitHub repository,
from the panel, where `Pause factory` or `Resume factory` comes before the container buttons and
asks for a confirmation ([rules](docs/SPEC-interactive.md#factory-pause-and-resume)). A paused
factory finishes its current step, then stops taking work, and the panel says so. The buttons send
`POST` requests to the actions `halt` and `resume`, protected the same way: `halt` opens an
issue labelled `factory:halt`, and `resume` closes the open ones. The repository must be named with
`--repo owner/name` (repeatable, or `FACTOWATCH_REPOS`, separated by commas or spaces) and its owner
needs a [token](#turn-them-on) in `FACTOWATCH_GITHUB_TOKEN_<OWNER>`. The confirmation names the repository, which each request sends as `{"repo":"owner/name"}`:
if the factory names another one by then, nothing is written. `GET /api/factories/NAME/halt` says
whether it is halted.
A blocked pull request can be retried the same way. When a factory of a repository named with
`--repo` is `waiting` on a pull request, its panel shows the title and last comments, a field for
your decision and a `Retry` button, which asks for a confirmation. The typed text stays through the
refreshes of the page and a reload of the tab. In `--demo --allow-actions`, try it on
`demo-waiting`. Behind the page, `GET /api/factories/NAME/retry` gives its title and last comments, and a protected `POST` to the
action `retry` with `{"repo":"owner/name","pr":7,"text":"..."}` posts the text as it is, then
replaces `status:blocked` by `status:in-review`, or removes `blocked`
([rules](docs/SPEC-interactive.md#retry-a-blocked-pull-request)).
To run it without a container, you need the Go version named in `go.mod` and access to the Docker
socket (not needed for `--demo`):

```sh
go run ./cmd/factowatch                             # serves on 127.0.0.1:8090
# the page: open http://127.0.0.1:8090/ in a browser
curl http://127.0.0.1:8090/healthz                  # ok
curl http://127.0.0.1:8090/api/factories            # the factories and their state
curl -N http://127.0.0.1:8090/api/factories/NAME/logs # follow a log, NAME being its container
curl http://127.0.0.1:8090/api/factories/NAME/timeline # what it did
go run ./cmd/factowatch --listen 127.0.0.1:9000     # another address
go run ./cmd/factowatch --docker-sock /path/to.sock # another socket
go run ./cmd/factowatch --watch my-container        # a factory by name, repeatable
go run ./cmd/factowatch --stuck-after 1h            # default 45m
go run ./cmd/factowatch --demo                      # fake factories, no Docker needed
go run ./cmd/factowatch --allow-actions             # also serve the actions
go run ./cmd/factowatch --demo --allow-actions      # try the buttons, factory pause included
go run ./cmd/factowatch --allow-actions --repo owner/name # also pause and resume its factory
```

The container labels `factowatch.name`, `factowatch.stuck-after` and `factowatch.repo`
(`owner/name`) set the display name, the delay and the GitHub repository of one factory. Requests whose `Host` is not `localhost` or a loopback address are refused.

## Report from any factory

Print `::factowatch::` and a JSON object at the start of a line, on standard output or error:

```sh
echo '::factowatch:: {"state":"working","step":"build","detail":"PR #12"}'
sleep 60 # your work goes here
echo '::factowatch:: {"state":"idle","detail":"build finished"}'
```

`state` is `working`, `checking`, `idle`, `waiting` (needs you), `paused` or `failed`; `step`
and `detail` are optional. A `step` that is a name, such as `build` or `reviewer`
(a lower case letter, then lower case letters, digits, `-` or `_`), shows on the pipeline of the
card. For a name outside the known steps there are two exceptions: on `checking` it shows as
`gates`, and on `paused` it does not show ([rules](docs/SPEC.md#pipeline)). These lines must reach the log of the container, so run them
as its main process or one it starts. A container that has exited shows as `down`.

## Status

- [x] M0 Skeleton
- [x] M1 Orchestrator parser
- [x] M2 Docker client
- [x] M3 Discovery and state
- [x] M4 Page
- [x] M5 Demo mode
- [x] M6 Generic protocol
- [x] M7 Packaging
- [x] M8 README
- [x] M9a Showcase page
- [x] M9b Releases
- [x] M10 Fresh errors
- [x] M11 Pipeline view
- [x] M12 At a glance
- [x] M13 Links
- [x] M14 Detail panel
- [x] M13a Compact cards
- [x] M13b Default port
- [x] M15a Log stream
- [x] M15b Logs in the panel
- [x] M15a Audit step
- [x] M15b Panel layout
- [x] M15c Dynamic agents
- [x] M16a Timeline data
- [x] M16b Timeline in the panel
- [x] M17 Notifications and links
- [x] M18 Write protection
- [x] M19a Container actions, server
- [x] M19b Container actions in the panel
- [x] M20 GitHub client
- [x] M21a Factory pause and resume, server
- [x] M21b Factory pause and resume in the panel
- [x] M22a Retry a blocked PR, server
- [x] M22b Retry a blocked PR in the panel
- [x] M23 Deployment and docs
- [x] M24 Hardening
