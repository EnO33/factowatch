package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
)

// actionTimeout bounds one action: Docker waits for a container to exit before
// it kills it, longer than a read takes.
const actionTimeout = 2 * time.Minute

// actionGrace is what an action under way still has once factowatch stops: less
// than the server waits for its requests.
const actionGrace = 4 * time.Second

// Actor does action to the factory named by id, and returns its display name.
type Actor func(ctx context.Context, id string, action factory.Action) (string, error)

var actions = []factory.Action{factory.Pause, factory.Unpause, factory.Restart, factory.Stop, factory.Start}

// containerAction runs one action at a time per factory and logs each. Those
// under way are cancelled a moment after shutdown is over.
func containerAction(shutdown context.Context, act Actor) http.HandlerFunc {
	var running sync.Map // the ids with an action under way
	return func(w http.ResponseWriter, r *http.Request) {
		id, action := r.PathValue("id"), factory.Action(r.PathValue("action"))
		if !slices.Contains(actions, action) {
			http.Error(w, "no such action", http.StatusNotFound)
			return
		}
		if _, busy := running.LoadOrStore(id, true); busy {
			const reason = "an action is already running on this factory"
			audit(action, "", id, reason)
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

		name, err := act(ctx, id, action)
		if err != nil {
			audit(action, name, id, err.Error())
			reason, status := explain(err)
			http.Error(w, reason, status)
			return
		}
		audit(action, name, id, "done")
		w.WriteHeader(http.StatusNoContent)
	}
}

// explain says in a short sentence why an action failed. What Docker says, which
// may tell much about the host, is only logged.
func explain(err error) (string, int) {
	var refused *docker.StatusError
	switch {
	case errors.Is(err, factory.ErrUnknown):
		return factory.ErrUnknown.Error(), http.StatusNotFound
	case errors.Is(err, factory.ErrState):
		return factory.ErrState.Error(), http.StatusConflict
	case errors.As(err, &refused):
		return fmt.Sprintf("Docker refused the action: status %d", refused.Code), http.StatusBadGateway
	}
	return "cannot reach Docker", http.StatusBadGateway
}

// audit logs one line for an action, dated by the logger. The values are quoted:
// none can start a line of its own.
func audit(action factory.Action, name, target, result string) {
	log.Printf("factowatch: audit action=%q factory=%q target=%q result=%q", action, name, target, result)
}
