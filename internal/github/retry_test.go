package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/factory"
)

func TestPullRequest(t *testing.T) {
	tests := []struct {
		name, answer string
		want         factory.PullRequest
	}{
		{"pull request", `{"title":"T","comments":3,"labels":[{"name":"status:blocked"}],"pull_request":{}}`,
			factory.PullRequest{Title: "T", Comments: 3, Labels: []string{"status:blocked"}}},
		// An issue is not retried, whatever its labels.
		{"issue", `{"title":"T","labels":[{"name":"blocked"}]}`, factory.PullRequest{Title: "T"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := fake(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/repos/owner/name/issues/7" {
					t.Errorf("request %s %s", r.Method, r.URL)
				}
				w.Write([]byte(tt.answer))
			}, "owner/name")
			got, err := c.PullRequest(context.Background(), "owner/name", 7)
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

// GitHub lists comments oldest first: the last ones are on the last pages.
func TestLastComments(t *testing.T) {
	tests := []struct {
		total, first, count int
		pages               []string
	}{
		{0, 0, 0, nil},
		{3, 1, 3, []string{"1"}},
		{20, 11, 10, []string{"2"}},
		{23, 14, 10, []string{"3", "2"}},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.total), func(t *testing.T) {
			var pages []string
			c := fake(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/owner/name/issues/7/comments" || r.URL.Query().Get("per_page") != "10" {
					t.Errorf("request %s", r.URL)
				}
				pages = append(pages, r.URL.Query().Get("page"))
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				list := []map[string]any{}
				for n := (page-1)*10 + 1; n <= min(page*10, tt.total); n++ {
					list = append(list, map[string]any{"body": strconv.Itoa(n),
						"created_at": "2026-12-30T10:00:00Z", "user": map[string]string{"login": "bot"}})
				}
				json.NewEncoder(w).Encode(list)
			}, "owner/name")
			got, err := c.Comments(context.Background(), "owner/name", 7, tt.total)
			if err != nil || len(got) != tt.count || !slices.Equal(pages, tt.pages) {
				t.Fatalf("got %d comments, pages %q, %v", len(got), pages, err)
			}
			for i, comment := range got {
				want := factory.Comment{Author: "bot", Body: strconv.Itoa(tt.first + i),
					At: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
				if comment != want {
					t.Errorf("comment %d: %+v, want %+v", i, comment, want)
				}
			}
		})
	}
}

func TestRetryWrites(t *testing.T) {
	var got []string
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.EscapedPath()+" "+string(body))
		switch {
		case r.URL.Path == "/repos/owner/name/issues/7/comments":
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{}`))
		case r.Method == http.MethodPost:
			w.Write([]byte(`[{"name":"status:in-review"}]`))
		default:
			w.Write([]byte(`[]`))
		}
	}, "owner/name")
	ctx := context.Background()
	for _, err := range []error{
		c.Comment(ctx, "owner/name", 7, "  ship it\n"),
		c.AddLabel(ctx, "owner/name", 7, "status:in-review"),
		c.RemoveLabel(ctx, "owner/name", 7, "status:blocked"),
		c.RemoveLabel(ctx, "owner/name", 7, "a/b"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		`POST /repos/owner/name/issues/7/comments {"body":"  ship it\n"}`,
		`POST /repos/owner/name/issues/7/labels {"labels":["status:in-review"]}`,
		`DELETE /repos/owner/name/issues/7/labels/status:blocked `,
		`DELETE /repos/owner/name/issues/7/labels/a%2Fb `,
	}
	if !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
}

func TestLabelNotAdded(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`[]`)) }, "owner/name")
	if err := c.AddLabel(context.Background(), "owner/name", 7, "status:in-review"); err == nil {
		t.Error("no error")
	}
}

func TestNoRetryOutsideTheList(t *testing.T) {
	c := fake(t, func(http.ResponseWriter, *http.Request) { t.Error("a request was sent") }, "owner/name")
	ctx := context.Background()
	_, read := c.PullRequest(ctx, "owner/other", 7)
	_, listed := c.Comments(ctx, "owner/other", 7, 1)
	for _, err := range []error{read, listed, c.Comment(ctx, "owner/other", 7, "x"),
		c.AddLabel(ctx, "owner/other", 7, "x"), c.RemoveLabel(ctx, "owner/other", 7, "x")} {
		if !errors.Is(err, ErrNotAllowed) {
			t.Errorf("error %v, want %v", err, ErrNotAllowed)
		}
	}
}
