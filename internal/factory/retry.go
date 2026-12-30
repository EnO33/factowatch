package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/EnO33/factowatch/internal/parser"
)

// The labels of a blocked pull request, and the one that asks for a new review.
const (
	statusBlocked  = "status:blocked"
	statusInReview = "status:in-review"
	plainBlocked   = "blocked"
)

var (
	// ErrNoText says that a retry has no decision to post.
	ErrNoText = errors.New("the decision is empty")
	// ErrNotBlocked says that there is no blocked pull request to retry.
	ErrNotBlocked = errors.New("no blocked pull request to retry")
	// ErrPosted says that a retry stopped after its comment was posted: sending
	// it again would post it twice.
	ErrPosted = errors.New("the comment was posted, but the labels were not all changed")
)

// PullRequest is what a retry needs to know of a pull request.
type PullRequest struct {
	Title    string
	Labels   []string
	Comments int // how many it has
}

// Comment is one comment of a pull request. All of it is untrusted text.
type Comment struct {
	Author string    `json:"author"`
	At     time.Time `json:"at,omitzero"`
	Body   string    `json:"body"`
}

// Review is the pull request a factory waits on, as its owner reads it before
// deciding.
type Review struct {
	Repo     string    `json:"repo"`
	PR       int       `json:"pr"`
	Title    string    `json:"title"`
	Blocked  bool      `json:"blocked"` // it has a blocked label: it can be retried
	Comments []Comment `json:"comments"`
}

// Review reads the pull request the factory named name waits on.
func (w Watcher) Review(ctx context.Context, name string) (Review, error) {
	_, f, err := w.find(ctx, name)
	switch {
	case err != nil:
		return Review{}, err
	case !f.Halt:
		return Review{}, ErrNoForge
	case f.Retry == 0:
		return Review{}, ErrNotBlocked
	}
	pull, err := w.Forge.PullRequest(ctx, f.Repo, f.Retry)
	if err != nil {
		return Review{}, fmt.Errorf("%w: %w", ErrForge, err)
	}
	comments, err := w.Forge.Comments(ctx, f.Repo, f.Retry, pull.Comments)
	if err != nil {
		return Review{}, fmt.Errorf("%w: %w", ErrForge, err)
	}
	return Review{
		Repo: f.Repo, PR: f.Retry, Title: pull.Title,
		Blocked:  len(blocking(pull.Labels)) > 0,
		Comments: append([]Comment{}, comments...), // encodes as [] rather than null
	}, nil
}

// blocking returns the labels that say a pull request is blocked, as spelled.
func blocking(labels []string) []string {
	var found []string
	for _, label := range labels {
		if strings.EqualFold(label, statusBlocked) || strings.EqualFold(label, plainBlocked) {
			found = append(found, label)
		}
	}
	return found
}

// retry posts the decision of the owner, exactly as typed, on the blocked pull
// request the factory waits on, then asks for one more review.
func (w Watcher) retry(ctx context.Context, f Factory, asked Confirmed) error {
	switch {
	case strings.TrimSpace(asked.Text) == "":
		return ErrNoText
	case !f.Halt:
		return ErrNoForge
	case asked.Repo != f.Repo || f.Retry == 0 || asked.PR != f.Retry:
		return ErrMoved
	}
	pull, err := w.Forge.PullRequest(ctx, f.Repo, f.Retry)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrForge, err)
	}
	labels := blocking(pull.Labels)
	if len(labels) == 0 {
		return ErrNotBlocked
	}
	if err := w.Forge.Comment(ctx, f.Repo, f.Retry, asked.Text); err != nil {
		return fmt.Errorf("%w: %w", ErrForge, err)
	}
	for _, label := range labels {
		// Added before the other is removed: a failure leaves the PR with a state.
		if strings.EqualFold(label, statusBlocked) {
			err = w.Forge.AddLabel(ctx, f.Repo, f.Retry, statusInReview)
		}
		if err == nil {
			err = w.Forge.RemoveLabel(ctx, f.Repo, f.Retry, label)
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrPosted, err)
		}
	}
	return nil
}

// waitingOn is the pull request a waiting factory needs a decision about, or 0.
func waitingOn(s parser.Status) int {
	if s.State != parser.Waiting {
		return 0
	}
	return parser.PullRequestNumber(s.Detail, s.Step)
}
