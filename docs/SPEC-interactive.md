# Specification: exploring and acting

Extends `docs/SPEC.md`. Where both speak, this file wins.

## 1. Explore (always on, read only)

### Factory identity
`id` is the container name. Routes take this id and resolve it against the detected factories
only. An unknown id is 404 and no call targets that container.

### Detail panel
Click or Enter on a card opens a side panel (full screen on a phone), closed with Escape. In a
window at least 60rem wide it sits beside the cards and hides none: the grid reflows into the
remaining width, and a click on another card shows that one. Narrower, it covers the page. The
URL fragment (`#factory=<id>`) keeps it open across reloads. It holds the header of the card,
the timeline and the logs.

### Logs
- `GET /api/factories/{id}/logs` streams with Server-Sent Events: the last 200 lines, then follow.
- Source: the Docker logs endpoint with `follow=1&timestamps=1`. Both stream formats.
- A message is `{"at":"<RFC3339>","text":"...","level":"..."}`, `at` left out when the line has no
  time. `level` is `error` (an orchestrator `✗`, a generic `failed`), `warning` (an orchestrator
  `⚠`) or `step` (any other line a parser reads), and is left out for the rest. The
  event `end` says that the log is over, `broken` that it cannot be read further: the reader
  closes the stream on both. A line longer than 1 MiB breaks it.
- Lines of level error and warning (`✗`, `⚠`) are highlighted. Filters: all, steps (every line with a
  level), problems (errors and warnings).
- Auto scroll stops when the user scrolls up, with a button to resume.
- The page keeps 2000 lines at most. Closing the panel closes the Docker stream (tested).
- ANSI escape sequences are removed. Text is rendered with `textContent`.

### Timeline
- `GET /api/factories/{id}/timeline?since=<RFC3339>` (default: last 24 hours), from the logs
  only (Docker `since` parameter). Nothing is stored.
- A segment: kind (agent, gates, waiting, paused, failed, idle), label, target, start, end, outcome.
- The answer is `{"segments":[...],"workingSeconds":0,"waitingSeconds":0,"merged":0,"sentBack":0,
  "running":true}`, oldest segment first, `running` saying whether the container runs. Only the last 10000 lines since that time are read,
  fewer when they exceed 16 MiB. Time working is the agent and gates segments.
- The last segment has no end. It counts until now, or not at all when the container is not
  running: the log does not say when it stopped.
- A segment cut short by a `starting` line has no end either, and never counts: the factory
  stopped at a time the log does not say. A generic factory has no such line.
- An agent or gates line that names no target is about the one of the work.
- An outcome is `done`, `no effect`, `merged`, `sent back`, `blocked` or `failed`, and is left out
  when no line says how a run ended. A line about another pull request says nothing of how
  gates ended.
- The panel shows a horizontal bar and the list under it, plus totals: time working, time
  waiting for the human, PRs merged, PRs sent back. It covers the last 24 hours and is read again
  at each refresh. The list is newest first. A segment whose end the log does not say is listed
  as such and leaves a hole in the bar.
- A log that starts in the middle of a step yields no invented start time.

### Browser notifications
- A button asks for permission. Never asked on page load.
- Notify when a factory enters `waiting`, `failed` or `stuck`. Once per entry, not on the first
  load, not on each refresh. Clicking focuses the page and opens the factory.
- The choice is kept in `localStorage`; reading and writing it may fail and must not break the page.

### Links
`PR #N` and `#N` link to `https://github.com/<repo>/issues/N`. The repository comes from the label
`factowatch.repo`, else from the `starting (repo=R` line. It must match
`^[A-Za-z0-9_-]+/\.*[A-Za-z0-9_-][A-Za-z0-9._-]*$`. The same rule applies to `factowatch.repo`, `--repo` and `FACTOWATCH_REPOS`.

## 2. Act (off by default)

### Switches
- `--allow-actions` or `FACTOWATCH_ALLOW_ACTIONS=1`. Without it the write routes are not
  registered (404) and the page shows no action button.
- `--repo owner/name` (repeatable, or `FACTOWATCH_REPOS`): the only repositories GitHub actions
  may touch. A repository read from a log or a label is never enough: any container can print one.
- One fine-grained token per owner: `FACTOWATCH_GITHUB_TOKEN_<OWNER>` (upper case, `-` becomes
  `_`), with Issues and Pull requests read and write. Without a token, GitHub actions are hidden.

### Request protection
All of these, or 403, checked in one middleware used by every write route:
- method POST and `Content-Type: application/json`;
- `Host` is local, and `Origin` is present and equals the page origin;
- header `X-FactoWatch-Token` equals a random value generated at start and put in the page.
No CORS header is ever sent. `Content-Security-Policy: default-src 'self'` and
`frame-ancestors 'none'` on the page. One action at a time per factory (409 otherwise).

### Container actions
`POST /api/factories/{id}/actions/{pause|unpause|restart|stop|start}`
- They map to the Docker endpoints of the same name. No other Docker write exists. The Docker
  client exposes one typed function per action, never a generic request.
- They apply by container state: `running` pause, restart, stop; `paused` unpause; `restarting`
  stop; `exited` and `created` start. Any other request is 409. Only the buttons valid for the
  state are shown: `GET /api/factories` names them in `actions`.
- A paused container shows as `paused`, with the detail `container paused`.
- Success is 204. An action has 2 minutes and goes on if the page goes away. When factowatch
  stops, an action still under way has 4 seconds, then is cancelled, so that it is logged.
- The confirmation says the consequence. Restart and stop while `working` or `checking` warn
  that the agent is interrupted and may leave uncommitted files.

### Factory pause and resume
- `POST /api/factories/{id}/actions/{halt|resume}`, protected and audited as the container
  actions. The body is `{"repo":"owner/name"}`, the repository named in the confirmation: when the
  factory no longer names it, the answer is 409 and nothing is sent to GitHub. The audit target
  is that repository. `GET /api/factories` says `"halt": true` for a factory whose repository is listed with
  `--repo` and has a token. Any other factory answers 409 and nothing is sent to GitHub.
- `GET /api/factories/{id}/halt` (only with `--allow-actions`) answers `{"halted":bool}`: whether
  the repository has an open `factory:halt` issue. A browser asking from another origin gets 403.
- Pause (`halt`): create an issue labelled `factory:halt`, titled `Paused from FactoWatch`, unless
  one is already open. The factory finishes its current step, then stops taking work. The page says
  so. GitHub silently drops labels set without push access: an issue created without the label is
  reported as a failure.
- Resume: close the open `factory:halt` issues of the repository, the first 100 at most.
- Preferred over the container pause, and presented first.

### Retry a blocked pull request
- Available when a factory is `waiting` on a PR. The panel shows the title and the last comments
  (plain text) and a required text field for the decision.
- The pull request is the first `PR #N` in the detail of the waiting factory, else in its step.
  `GET /api/factories` names it in `retry`, for a factory that says `"halt": true`.
- `GET /api/factories/{id}/retry` (only with `--allow-actions`) answers
  `{"repo":"owner/name","pr":7,"title":"...","blocked":true,"comments":[{"author":"...","at":"<RFC3339>","body":"..."}]}`,
  with the last 10 comments of the conversation, oldest first. Review comments on the code are not
  read. A browser asking from another origin gets 403.
- `POST /api/factories/{id}/actions/retry`, protected and audited as the other actions, takes
  `{"repo":"owner/name","pr":7,"text":"..."}`. A text that is empty or only spaces is 400. A
  repository or pull request that is no longer the one of the factory is 409, as is a pull request
  without a blocked label. None of these writes anything. The audit target is `owner/name#7`.
- When the labels cannot all be changed after the comment is posted, the answer says that it was.
- Posts exactly the text typed by the owner, then replaces the blocked label by the in-review
  label: `status:blocked` to `status:in-review`, or `blocked` removed, depending on which the PR has.
- Never move it to changes requested: orchestrators count review rounds and would block it again
  at once. One retry means one more review.
- FactoWatch never writes, completes or suggests the text.
- A refresh leaves the typed text alone. It is kept for each pull request until it is posted, also
  across a reload of the tab when the browser allows storage. The pull request is read again at
  most every 30 s, and after each retry.

### Audit
Each action logs one line: time, action, factory, target, result. Never a token or a comment body.
The last 20 are shown in the panel, newest first, from `GET /api/audit` (only with
`--allow-actions`). They are kept in memory. A failed action shows there the short sentence of
Errors; what Docker said is only in the log.

### Errors
GitHub and Docker errors reach the page as a short sentence with the status code. No token, no
header, no raw response body.

## Demo mode
`--demo` serves logs, timeline and fake actions that change the fake state. It never touches
Docker or GitHub, and works with and without `--allow-actions`.
