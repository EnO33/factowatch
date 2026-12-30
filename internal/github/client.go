// Package github talks to the GitHub REST API, about the repositories the owner
// listed only. A repository read from a log or a label is never enough.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/EnO33/factowatch/internal/parser"
)

// maxBody bounds what is read of one answer.
const maxBody = 16 << 20

// haltLabel marks the issue that pauses a factory.
const haltLabel = "factory:halt"

var (
	// ErrNotAllowed says that a repository is not in the list.
	ErrNotAllowed = errors.New("repository not allowed")
	// ErrNoToken says that the owner of a repository has no token.
	ErrNoToken = errors.New("no token for this owner")
)

// StatusError is a request GitHub answered with a failure. It holds nothing of
// the answer but its status.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("GitHub answered status %d", e.Code)
}

// Client sends requests about the listed repositories, each with the token of
// its owner.
type Client struct {
	base  string
	http  *http.Client
	repos []string
	env   func(string) string
}

// New returns a client for the repositories in repos, each as owner/name. The
// token of an owner is env("FACTOWATCH_GITHUB_TOKEN_<OWNER>").
func New(repos []string, env func(string) string) (*Client, error) {
	for _, repo := range repos {
		if parser.Repository(repo) == "" {
			return nil, fmt.Errorf("repository %q is not owner/name", repo)
		}
	}
	return &Client{
		base: "https://api.github.com",
		http: &http.Client{
			Timeout: 10 * time.Second,
			// A redirect is an answer: the token goes nowhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		repos: slices.Clone(repos),
		env:   env,
	}, nil
}

// HaltIssues returns the numbers of the open halt issues of a repository, the
// first 100 at most. Pull requests are not issues here.
func (c *Client) HaltIssues(ctx context.Context, repo string) ([]int, error) {
	var list []struct {
		Number      int       `json:"number"`
		PullRequest *struct{} `json:"pull_request"`
	}
	query := url.Values{"labels": {haltLabel}, "state": {"open"}, "per_page": {"100"}}
	if err := c.get(ctx, repo, "/issues?"+query.Encode(), &list); err != nil {
		return nil, fmt.Errorf("halt issues of %q: %w", repo, err)
	}
	var numbers []int
	for _, issue := range list {
		if issue.PullRequest == nil {
			numbers = append(numbers, issue.Number)
		}
	}
	return numbers, nil
}

// get decodes into answer what GitHub says about path, below a repository. It
// sends nothing unless the repository is listed and its owner has a token.
func (c *Client) get(ctx context.Context, repo, path string, answer any) error {
	// GitHub ignores the case of names. The listed spelling is the one sent.
	i := slices.IndexFunc(c.repos, func(listed string) bool { return strings.EqualFold(listed, repo) })
	if i < 0 {
		return ErrNotAllowed
	}
	owner, name, _ := strings.Cut(c.repos[i], "/")
	token := strings.TrimSpace(c.env("FACTOWATCH_GITHUB_TOKEN_" + strings.ToUpper(strings.ReplaceAll(owner, "-", "_"))))
	if token == "" {
		return ErrNoToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.base+"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "factowatch")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &StatusError{res.StatusCode}
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(answer)
}
