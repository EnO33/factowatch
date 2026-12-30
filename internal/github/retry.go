package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/EnO33/factowatch/internal/factory"
)

// lastComments is how many comments of a pull request are read.
const lastComments = 10

func issuePath(number int) string { return "/issues/" + strconv.Itoa(number) }

// PullRequest reads a pull request. An issue that is not one comes without its
// labels, so that nothing is retried on it.
func (c *Client) PullRequest(ctx context.Context, repo string, number int) (factory.PullRequest, error) {
	var issue struct {
		Title       string    `json:"title"`
		Comments    int       `json:"comments"`
		Labels      []label   `json:"labels"`
		PullRequest *struct{} `json:"pull_request"`
	}
	if err := c.get(ctx, repo, issuePath(number), &issue); err != nil {
		return factory.PullRequest{}, fmt.Errorf("pull request %d of %q: %w", number, repo, err)
	}
	pull := factory.PullRequest{Title: issue.Title, Comments: issue.Comments}
	if issue.PullRequest != nil {
		for _, l := range issue.Labels {
			pull.Labels = append(pull.Labels, l.Name)
		}
	}
	return pull, nil
}

// Comments returns the last comments of a pull request that has total of them,
// oldest first. GitHub only lists them in that order, so they are on the last
// page, and on the one before when the last is not full.
func (c *Client) Comments(ctx context.Context, repo string, number, total int) ([]factory.Comment, error) {
	var comments []factory.Comment
	for page := (total + lastComments - 1) / lastComments; page > 0 && len(comments) < lastComments; page-- {
		var list []struct {
			Body string    `json:"body"`
			At   time.Time `json:"created_at"`
			User struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		query := url.Values{"per_page": {strconv.Itoa(lastComments)}, "page": {strconv.Itoa(page)}}
		if err := c.get(ctx, repo, issuePath(number)+"/comments?"+query.Encode(), &list); err != nil {
			return nil, fmt.Errorf("comments of %d in %q: %w", number, repo, err)
		}
		older := make([]factory.Comment, len(list))
		for i, one := range list {
			older[i] = factory.Comment{Author: one.User.Login, At: one.At, Body: one.Body}
		}
		comments = append(older, comments...)
	}
	return comments[max(0, len(comments)-lastComments):], nil
}

// Comment posts text on a pull request, as it is.
func (c *Client) Comment(ctx context.Context, repo string, number int, text string) error {
	var posted struct{}
	body := map[string]string{"body": text}
	if err := c.send(ctx, http.MethodPost, repo, issuePath(number)+"/comments", body, http.StatusCreated, &posted); err != nil {
		return fmt.Errorf("comment on %d of %q: %w", number, repo, err)
	}
	return nil
}

// AddLabel adds a label to a pull request.
func (c *Client) AddLabel(ctx context.Context, repo string, number int, name string) error {
	var labels []label
	body := map[string][]string{"labels": {name}}
	err := c.send(ctx, http.MethodPost, repo, issuePath(number)+"/labels", body, http.StatusOK, &labels)
	if err == nil && !has(labels, name) {
		err = errors.New("GitHub did not set the label")
	}
	if err != nil {
		return fmt.Errorf("label %d of %q: %w", number, repo, err)
	}
	return nil
}

// RemoveLabel removes a label from a pull request.
func (c *Client) RemoveLabel(ctx context.Context, repo string, number int, name string) error {
	var remaining []label
	path := issuePath(number) + "/labels/" + url.PathEscape(name)
	if err := c.send(ctx, http.MethodDelete, repo, path, nil, http.StatusOK, &remaining); err != nil {
		return fmt.Errorf("remove a label of %d in %q: %w", number, repo, err)
	}
	return nil
}
