package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const secret = "github_pat_secret"

var env = map[string]string{
	"FACTOWATCH_GITHUB_TOKEN_OWNER":  secret,
	"FACTOWATCH_GITHUB_TOKEN_MY_ORG": " other-token\n",
	"FACTOWATCH_GITHUB_TOKEN_BROKEN": "two\nlines",
}

// fake returns a client of a GitHub that answers with h.
func fake(t *testing.T, h http.HandlerFunc, repos ...string) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(repos, func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	c.base = srv.URL
	return c
}

func TestHaltIssues(t *testing.T) {
	tests := []struct {
		name, repo, path, token string
	}{
		{"listed", "owner/name", "/repos/owner/name/issues", secret},
		{"other case, as listed", "Owner/NAME", "/repos/owner/name/issues", secret},
		{"token of another owner", "my-org/tool", "/repos/my-org/tool/issues", "other-token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := fake(t, func(w http.ResponseWriter, r *http.Request) {
				got := []string{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"),
					r.Header.Get("Accept"), r.Header.Get("X-GitHub-Api-Version"), r.Header.Get("User-Agent")}
				want := []string{"GET", tt.path, "labels=factory%3Ahalt&per_page=100&state=open", "Bearer " + tt.token,
					"application/vnd.github+json", "2026-03-10", "factowatch"}
				if !slices.Equal(got, want) {
					t.Errorf("request %q, want %q", got, want)
				}
				w.Write([]byte(`[{"number":7},{"number":8,"pull_request":{}},{"number":3}]`))
			}, "owner/name", "my-org/tool")
			got, err := c.HaltIssues(context.Background(), tt.repo)
			if err != nil || !slices.Equal(got, []int{7, 3}) {
				t.Fatalf("got %v, %v, want [7 3]", got, err)
			}
		})
	}
}

func TestNothingIsSent(t *testing.T) {
	tests := []struct {
		name, repo string
		want       error
	}{
		{"not listed", "owner/other", ErrNotAllowed},
		{"same name, other owner", "my-org/name", ErrNotAllowed},
		{"longer name", "owner/name2", ErrNotAllowed},
		{"path below a listed one", "owner/name/../other", ErrNotAllowed},
		{"query after a listed one", "owner/name?x=1", ErrNotAllowed},
		{"empty", "", ErrNotAllowed},
		{"no token for the owner", "nobody/name", ErrNoToken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := fake(t, func(_ http.ResponseWriter, r *http.Request) {
				t.Errorf("request sent: %s %s", r.Method, r.URL)
			}, "owner/name", "nobody/name")
			if _, err := c.HaltIssues(context.Background(), tt.repo); !errors.Is(err, tt.want) {
				t.Fatalf("error %v, want %v", err, tt.want)
			}
		})
	}
}

func TestInvalidAllowList(t *testing.T) {
	for _, name := range []string{"", "name", "owner/", "owner/..", "owner/name/more", "https://github.com/o/n"} {
		if _, err := New([]string{name}, func(string) string { return "" }); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

func TestFailures(t *testing.T) {
	answer := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(body))
		}
	}
	tests := []struct {
		name, repo string
		handler    http.HandlerFunc
		code       int // 0: not a refusal of GitHub
	}{
		{"refused", "owner/name", answer(401, `{"message":"`+secret+` is bad"}`), 401},
		{"not found", "owner/name", answer(404, `{"message":"raw body"}`), 404},
		{"redirect not followed", "owner/name", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/elsewhere" {
				t.Error("redirect followed")
			}
			http.Redirect(w, r, "/elsewhere", http.StatusMovedPermanently)
		}, 301},
		{"not JSON", "owner/name", answer(200, "raw body"), 0},
		{"unusable token", "broken/name", answer(200, "[]"), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := fake(t, tt.handler, "owner/name", "broken/name")
			_, err := c.HaltIssues(context.Background(), tt.repo)
			if err == nil {
				t.Fatal("no error")
			}
			for _, leak := range []string{secret, "two", "raw body", "Bearer"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error holds %q: %v", leak, err)
				}
			}
			var refused *StatusError
			if errors.As(err, &refused) != (tt.code != 0) || tt.code != 0 && refused.Code != tt.code {
				t.Errorf("error %v, want status %d", err, tt.code)
			}
		})
	}
}

func TestTokenGoesToGitHub(t *testing.T) {
	c, err := New(nil, func(string) string { return "" })
	if err != nil || c.base != "https://api.github.com" || c.http.Timeout == 0 {
		t.Fatalf("base %q, timeout %v, %v", c.base, c.http.Timeout, err)
	}
}

func TestHaltWrites(t *testing.T) {
	var got []string
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, strings.Join([]string{r.Method, r.URL.Path, string(body),
			r.Header.Get("Content-Type"), r.Header.Get("Authorization")}, " "))
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"number":9,"labels":[{"name":"factory:halt"}]}`))
			return
		}
		w.Write([]byte(`{"number":9}`))
	}, "owner/name")
	if err := c.OpenHalt(context.Background(), "owner/name"); err != nil {
		t.Fatal(err)
	}
	if err := c.CloseIssue(context.Background(), "owner/name", 9); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /repos/owner/name/issues {"labels":["factory:halt"],"title":"Paused from FactoWatch"} application/json Bearer ` + secret,
		`PATCH /repos/owner/name/issues/9 {"state":"closed"} application/json Bearer ` + secret,
	}
	if !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
}

// GitHub drops the labels of a token without the right to set them: the factory
// would not stop, so that is a failure.
func TestHaltWithoutLabel(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"number":9,"labels":[]}`))
	}, "owner/name")
	if err := c.OpenHalt(context.Background(), "owner/name"); !errors.Is(err, ErrNoLabel) {
		t.Errorf("error %v, want %v", err, ErrNoLabel)
	}
}

func TestNoWriteOutsideTheList(t *testing.T) {
	c := fake(t, func(http.ResponseWriter, *http.Request) { t.Error("a request was sent") }, "owner/name", "nobody/name")
	for repo, want := range map[string]error{"owner/other": ErrNotAllowed, "nobody/name": ErrNoToken} {
		for _, err := range []error{c.OpenHalt(context.Background(), repo), c.CloseIssue(context.Background(), repo, 1)} {
			if !errors.Is(err, want) {
				t.Errorf("%s: error %v, want %v", repo, err, want)
			}
		}
		if c.Ready(repo) {
			t.Errorf("%s is ready", repo)
		}
	}
	if !c.Ready("Owner/Name") {
		t.Error("a listed repository with a token is not ready")
	}
}

// The allow list takes no character that needs escaping. The path is escaped all
// the same, should that pattern ever loosen.
func TestPathSegmentsAreEscaped(t *testing.T) {
	var got string
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
		w.Write([]byte(`[]`))
	}, "owner/name")
	c.repos = []string{"owner/a?b#c"} // past the check of New
	if _, err := c.HaltIssues(context.Background(), "owner/a?b#c"); err != nil {
		t.Fatal(err)
	}
	if want := "/repos/owner/a%3Fb%23c/issues"; got != want {
		t.Errorf("asked %q, want %q", got, want)
	}
}
