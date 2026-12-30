// Package github talks to the GitHub REST API, about the repositories the owner
// listed only. A repository read from a log or a label is never enough.
package github

import (
	"bytes"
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
	// ErrNoLabel says that GitHub opened a halt issue without its label.
	ErrNoLabel = errors.New("the issue was opened without the factory:halt label")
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

// OpenHalt opens the issue that pauses the factory of a repository.
func (c *Client) OpenHalt(ctx context.Context, repo string) error {
	var issue struct {
		Labels []label `json:"labels"`
	}
	body := map[string]any{"title": "Paused from FactoWatch", "labels": []string{haltLabel}}
	if err := c.send(ctx, http.MethodPost, repo, "/issues", body, http.StatusCreated, &issue); err != nil {
		return fmt.Errorf("open a halt issue in %q: %w", repo, err)
	}
	// GitHub silently drops the labels of a token that may not set them.
	if !has(issue.Labels, haltLabel) {
		return fmt.Errorf("open a halt issue in %q: %w", repo, ErrNoLabel)
	}
	return nil
}

type label struct {
	Name string `json:"name"`
}

// has says whether name is among the labels. GitHub ignores its case.
func has(labels []label, name string) bool {
	return slices.ContainsFunc(labels, func(l label) bool { return strings.EqualFold(l.Name, name) })
}

// CloseIssue closes one issue of a repository.
func (c *Client) CloseIssue(ctx context.Context, repo string, number int) error {
	var issue struct{}
	body := map[string]string{"state": "closed"}
	if err := c.send(ctx, http.MethodPatch, repo, issuePath(number), body, http.StatusOK, &issue); err != nil {
		return fmt.Errorf("close issue %d of %q: %w", number, repo, err)
	}
	return nil
}

// Ready says whether requests can be sent about a repository: it is listed and
// its owner has a token.
func (c *Client) Ready(repo string) bool {
	_, _, err := c.access(repo)
	return err == nil
}

// access returns a listed repository, as listed, and the token of its owner.
func (c *Client) access(repo string) (listed, token string, err error) {
	// GitHub ignores the case of names. The listed spelling is the one sent.
	i := slices.IndexFunc(c.repos, func(listed string) bool { return strings.EqualFold(listed, repo) })
	if i < 0 {
		return "", "", ErrNotAllowed
	}
	owner, _, _ := strings.Cut(c.repos[i], "/")
	token = strings.TrimSpace(c.env("FACTOWATCH_GITHUB_TOKEN_" + strings.ToUpper(strings.ReplaceAll(owner, "-", "_"))))
	if token == "" {
		return "", "", ErrNoToken
	}
	return c.repos[i], token, nil
}

func (c *Client) get(ctx context.Context, repo, path string, answer any) error {
	return c.send(ctx, http.MethodGet, repo, path, nil, http.StatusOK, answer)
}

// send makes one request about path, below a repository, with body as JSON when
// there is one, and decodes into answer what GitHub says if its status is want.
// It sends nothing unless the repository is listed and its owner has a token.
func (c *Client) send(ctx context.Context, method, repo, path string, body any, want int, answer any) error {
	listed, token, err := c.access(repo)
	if err != nil {
		return err
	}
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(encoded)
	}
	owner, name, _ := strings.Cut(listed, "/")
	req, err := http.NewRequestWithContext(ctx, method,
		c.base+"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+path, payload)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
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
	if res.StatusCode != want {
		return &StatusError{res.StatusCode}
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(answer)
}
