package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/github"
	"github.com/EnO33/factowatch/internal/parser"
)

// actionTimeout bounds one action: Docker waits for a container to exit before
// it kills it, longer than a read takes.
const actionTimeout = 2 * time.Minute

// actionGrace is what an action under way still has once factowatch stops: less
// than the server waits for its requests.
const actionGrace = 4 * time.Second

// Actor does action to the factory named by id, and returns its display name. A
// halt or a resume writes to repo only, the repository the owner confirmed.
type Actor func(ctx context.Context, id string, action factory.Action, repo string) (string, error)

var actions = []factory.Action{factory.Pause, factory.Unpause, factory.Restart, factory.Stop, factory.Start}

// The actions on the factory, through its repository.
var haltActions = []factory.Action{factory.Halt, factory.Resume}

// entry is one audit line as the page shows it.
type entry struct {
	At      time.Time      `json:"at"`
	Action  factory.Action `json:"action"`
	Factory string         `json:"factory,omitempty"`
	Target  string         `json:"target"`
	Result  string         `json:"result"`
}

// keptEntries is how many audit lines the page shows.
const keptEntries = 20

// trail holds the last audit lines, the newest first.
type trail struct {
	mu      sync.Mutex
	entries []entry
}

// record logs one line for an action, dated by the logger, and keeps it for the
// page. The page is told result; cause, when there is one, is logged instead. The
// values are quoted: none can start a line of its own.
func (t *trail) record(action factory.Action, name, target, result string, cause error) {
	logged := result
	if cause != nil {
		logged = cause.Error()
	}
	log.Printf("factowatch: audit action=%q factory=%q target=%q result=%q", action, name, target, logged)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entries = slices.Insert(t.entries, 0, entry{time.Now(), action, name, target, result})
	t.entries = t.entries[:min(len(t.entries), keptEntries)]
}

// recent answers with the lines kept.
func (t *trail) recent(w http.ResponseWriter, _ *http.Request) {
	t.mu.Lock()
	entries := append([]entry{}, t.entries...) // encodes as [] rather than null
	t.mu.Unlock()
	writeJSON(w, "audit", entries)
}

// runAction runs one action at a time per factory and logs each. Those
// under way are cancelled a moment after shutdown is over.
func runAction(shutdown context.Context, act Actor, audit *trail) http.HandlerFunc {
	var running sync.Map // the ids with an action under way
	return func(w http.ResponseWriter, r *http.Request) {
		id, action := r.PathValue("id"), factory.Action(r.PathValue("action"))
		if !slices.Contains(actions, action) && !slices.Contains(haltActions, action) {
			http.Error(w, "no such action", http.StatusNotFound)
			return
		}
		// The target of a halt or a resume is the repository, of the others the
		// container.
		repo, target := "", id
		if slices.Contains(haltActions, action) {
			if repo = confirmed(r); repo != "" {
				target = repo
			}
		}
		if _, busy := running.LoadOrStore(id, true); busy {
			const reason = "an action is already running on this factory"
			audit.record(action, "", target, reason, nil)
			http.Error(w, reason, http.StatusConflict)
			return
		}
		defer running.Delete(id)
		// Once asked, an action runs to its end even if the page goes away, so
		// that its result is known and logged.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), actionTimeout)
		defer cancel()
		defer context.AfterFunc(shutdown, func() { time.AfterFunc(actionGrace, cancel) })()
		// The server gives an answer less time than an action may take. A writer
		// that has no deadline to move needs none.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(actionTimeout + 10*time.Second))

		name, err := act(ctx, id, action, repo)
		if err != nil {
			reason, status := explain(err)
			audit.record(action, name, target, reason, err)
			http.Error(w, reason, status)
			return
		}
		audit.record(action, name, target, "done", nil)
		w.WriteHeader(http.StatusNoContent)
	}
}

// confirmed is the repository the body of the request names, "" when it names
// none: no factory is halted or resumed without one.
func confirmed(r *http.Request) string {
	var body struct {
		Repo string `json:"repo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return ""
	}
	return parser.Repository(body.Repo)
}

// haltState answers whether a factory is halted. Each answer costs a request to
// GitHub, so a browser may only ask from the page itself.
func haltState(halted func(context.Context, string) (bool, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Other clients and old browsers send no such header.
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "asked from another site", http.StatusForbidden)
			return
		}
		is, err := halted(r.Context(), r.PathValue("id"))
		if err != nil {
			log.Printf("factowatch: halt state of %q: %q", r.PathValue("id"), err)
			reason, status := explain(err)
			http.Error(w, reason, status)
			return
		}
		writeJSON(w, "halt state", map[string]bool{"halted": is})
	}
}

// explain says in a short sentence why a request to Docker or GitHub failed. What
// they say, which may tell much about the host, is only logged.
func explain(err error) (string, int) {
	var refused *docker.StatusError
	var forge *github.StatusError
	switch {
	case errors.Is(err, factory.ErrUnknown):
		return factory.ErrUnknown.Error(), http.StatusNotFound
	case errors.Is(err, factory.ErrState):
		return factory.ErrState.Error(), http.StatusConflict
	case errors.Is(err, factory.ErrMoved):
		return factory.ErrMoved.Error(), http.StatusConflict
	case errors.Is(err, factory.ErrNoForge):
		return factory.ErrNoForge.Error(), http.StatusConflict
	case errors.As(err, &forge):
		return fmt.Sprintf("GitHub refused the request: status %d", forge.Code), http.StatusBadGateway
	case errors.Is(err, github.ErrNoLabel):
		return github.ErrNoLabel.Error(), http.StatusBadGateway
	case errors.Is(err, factory.ErrForge):
		return "cannot reach GitHub", http.StatusBadGateway
	case errors.As(err, &refused):
		return fmt.Sprintf("Docker refused the action: status %d", refused.Code), http.StatusBadGateway
	}
	return "cannot reach Docker", http.StatusBadGateway
}
