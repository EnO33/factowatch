package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

type running struct{ factory.Source }

func (running) Containers(context.Context) ([]docker.Container, error) {
	return []docker.Container{{ID: "a", Name: "alpha", State: "running",
		Labels: map[string]string{"factowatch.enable": "true", "factowatch.repo": "owner/name"}}}, nil
}
func (running) Logs(context.Context, string) ([]parser.Line, error) { return nil, nil }

// A factory paused then resumed through this client leaves no open halt issue.
func TestPauseThenResume(t *testing.T) {
	open := map[int]bool{}
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		var number int
		switch r.Method {
		case http.MethodPost:
			open[len(open)+1] = true
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"labels":[{"name":"factory:halt"}]}`))
		case http.MethodPatch:
			fmt.Sscan(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], &number)
			open[number] = false
			w.Write([]byte(`{}`))
		default:
			list := []map[string]int{}
			for n, is := range open {
				if is {
					list = append(list, map[string]int{"number": n})
				}
			}
			json.NewEncoder(w).Encode(list)
		}
	}, "owner/name")
	w := factory.Watcher{Source: running{}, Forge: c}
	for _, step := range []struct {
		action factory.Action
		halted bool
	}{{factory.Halt, true}, {factory.Resume, false}} {
		if _, err := w.Act(context.Background(), "alpha", step.action, factory.Confirmed{Repo: "owner/name"}); err != nil {
			t.Fatalf("%s: %v", step.action, err)
		}
		if halted, err := w.Halted(context.Background(), "alpha"); err != nil || halted != step.halted {
			t.Fatalf("after %s: halted %v, %v", step.action, halted, err)
		}
	}
	if len(open) != 1 || open[1] {
		t.Errorf("issues %v, want one, closed", open)
	}
}
