# Specification (v1)

## Source
Docker Engine API over the unix socket (`/var/run/docker.sock`, flag `--docker-sock`):
`GET /containers/json?all=1` and `GET /containers/{id}/logs?stdout=1&stderr=1&tail=500&timestamps=1`.
Without a TTY the log stream is multiplexed: an 8 byte header (stream type, 3 zero bytes,
big endian uint32 length) precedes each frame. With a TTY it is raw. Handle both.
On Docker Desktop for Windows the binary runs in a container with the socket mounted.

A container is a factory if it has the label `factowatch.enable=true`, is named with `--watch`,
or its recent logs contain a line one of the parsers recognises. The display name is the label
`factowatch.name`, else the Compose project, else the container name.

## Address
The binary listens on `127.0.0.1:8090`, or on the address of `--listen`. `compose.yaml` publishes
the page on `127.0.0.1:8090`; `FACTOWATCH_PORT` changes that port, never the address. Inside its
container the binary listens on port 8080.

## States
`working`, `checking` (gates), `idle`, `waiting` (needs the human), `paused`, `failed`,
`stuck` (derived), `down` (container not running), `unknown`. A paused container is `paused`, not
`down`.

## Parser 1: orchestrator logs
Line: `2026-12-30T10:00:00Z [orchestrator] <message>`

| Message | State | Step / detail |
|---|---|---|
| `starting (repo=R, wip=N)` | idle | repository R |
| `→ <agent>: <mission>` | working | agent, mission |
| `✓ <agent> (log: ...)` | idle | last finished agent |
| `✗ <agent> failed (...). Pausing Ns. ...` | failed | retry at time + N |
| `⚠ <agent> had no effect on <target>: ...` | idle | warning |
| `gates on PR #N (<sha>)` | checking | PR N |
| `✓ PR #N merged` | idle | last merge |
| `✗ PR #N sent back to changes-requested` | idle | warning |
| `✗ PR #N: ... blocked for the board`, `✗ merge of PR #N refused ...` | waiting | PR N |
| `the factory is waiting for the board: <list>` | waiting | list |
| `the factory is idle: <summary>`, `nothing to do` | idle | keep an earlier `waiting` |
| `factory:halt issue open: paused`, `factory:halt state unreadable: ...` | paused | halt |
| `workspace disk above N GB: paused` | paused | disk |

Unknown messages change nothing. The state is the fold of the lines in order, and `since` is the
time of the line that entered the current state or step (repeats do not reset it).

## Parser 2: generic protocol
Any factory can print, on its own line:
`::factowatch:: {"state":"working","step":"reviewer","detail":"PR #12"}`
`since` is the Docker timestamp of the line.

The line starts with `::factowatch:: ` and holds one JSON object. `state` is required: `working`,
`checking`, `idle`, `waiting`, `paused` or `failed`. `step` and `detail` are optional strings.
Any other line changes nothing. As for the orchestrator, repeating a state and step does not reset
`since`, and an object without a step stays in the current one. The `detail` of a `failed` state is
the last error. Both parsers fold the same log in order.

## Errors and warnings
A card shows the latest failure or warning (`lastError`) and its age, counted from the line that
said it (`lastErrorAt`).

Its target is the pull request the line names (`PR #N`). A line that names none is about what the
factory was working on: for the orchestrator, the pull request of the last mission or else the
roadmap; for the generic protocol, the pull request named in `step` or `detail`, or else the step.
Only the lines read count: when the mission is older than them, the orchestrator error is about
the roadmap.

A generic line that names no pull request and repeats the step of the last `working` or `checking`
line stays on the target of that work.
An `idle` right after `working` or `checking` ends that run: it is about the target of the run,
whatever its own `step` or `detail` says.

It disappears when a later line shows progress on the same target:

- `✓ <agent>` after a mission on that target, `gates on PR #N` or `✓ PR #N merged`;
- any merged pull request, when the target is the roadmap;
- in the generic protocol, `checking`, or `idle` right after `working` or `checking`.

An agent or step that only starts, `nothing to do` and resting after a failure do not clear it.

## Pipeline
Every agent the lines name is a step. A card shows the known steps `developer`, `reviewer`,
`security`, `security-auditor`, `gates` and `merge` in that order, any other agent before them, in
order of first appearance, and highlights the one the factory is at. Only the steps named in the
lines read are shown, so a factory without an auditor has no `security-auditor` step.

A name is a lower case letter followed by at most 31 lower case letters, digits, `-` or `_`: any
other text is not a step. At most 8 agents outside the known steps are shown, the first ones named.
While the factory is at one more, nothing is highlighted.

| Line | Step |
|---|---|
| `→`, `✓`, `✗` or `⚠` followed by an agent | that agent |
| `gates on PR #N` | gates |
| `✓ PR #N merged`, `✗ merge of PR #N refused ...` | merge |
| generic protocol with `step` set to a known step | that step |
| generic protocol, `checking` with another or no `step` | gates |
| generic protocol, `working`, `idle`, `waiting` or `failed` with another name as `step` | that agent |

The highlight stays on the last step named, also once that step is over. An `idle` factory runs
nothing: that step is then only marked, by its edge, and not highlighted. A card does not write the
step again under the pipeline when it is the highlighted or marked one. The highlight and the mark
go away on
`starting`, `nothing to do`, `the factory is idle`, `the factory is waiting for the board` (unless
the factory already is `waiting`, for the two idle messages), on a pause and on a mission for
an agent whose name is not a step. In the generic protocol it goes away on a `step` that is not a
name, on `paused` without a known step and on an `idle` that does not end a run. A `down` factory shows no pipeline.

## Links
The repository is the label `factowatch.repo` of the container, else the `R` of the last
`starting (repo=R, wip=N)` line read, kept only when it has the form `owner/name` of GitHub. A
label of another form gives no repository, whatever the log says. The generic protocol does not
name one. When it is known, each
`#N` in the step, detail and last error of a card links to `https://github.com/R/issues/N`, which
GitHub redirects for a pull request. A `#N` that follows a letter, a digit, `_`, `/` or `&` stays
text. Without a repository, nothing links: without the label, that is also the case when the `starting`
line is older than the lines read.

## At a glance
Above the cards, the page counts the factories in each state, `stuck`, `failed`, `waiting` and
`down` first; a state with none is left out. The title of the tab and its icon tell when factories
are `stuck` or `failed`. When the factories cannot be read, both say so rather than keep the last
news. The cards share the width of the screen.

## Sizes
The page is compact, so that six factories fit a 1080p screen without scrolling. A `Large` box
gives larger text and spacing for a wall screen. The browser remembers it, in its local storage.

## Stuck
`working` or `checking` for longer than `--stuck-after` (default 45m, label
`factowatch.stuck-after` overrides) becomes `stuck`. The orchestrator is silent while an agent
runs, so duration is the only signal: the page says "no progress for 52 min", not "crashed".

## Output
`GET /api/factories` returns JSON. `GET /` is one page: a card per factory (colour and text
label, step, detail, duration, last error), `stuck`, `failed` and `waiting` first, refreshed every
5 s, readable on a phone, light and dark. `--demo` serves fake factories without Docker.
