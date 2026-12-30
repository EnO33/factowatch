// Package docker reads containers and their logs from the Docker Engine API.
// The socket grants control of the host: apart from GET requests, it only sends
// the five container actions, one typed method each.
package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/EnO33/factowatch/internal/parser"
)

// maxBody bounds what one answer may hold in memory: log text is untrusted.
const maxBody = 16 << 20

var errTooLarge = fmt.Errorf("answer larger than %d MiB", maxBody>>20)

// maxLine bounds one line of a followed log.
const maxLine = 1 << 20

// Client talks to the daemon behind a unix socket.
type Client struct {
	http   *http.Client
	stream *http.Client // without a timeout: the context of the caller ends the request
}

// New returns a client of the daemon listening on socket. It does not connect.
func New(socket string) *Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}
	return &Client{
		http:   &http.Client{Timeout: 10 * time.Second, Transport: transport},
		stream: &http.Client{Transport: transport},
	}
}

// Container is one container of the daemon, running or not.
type Container struct {
	ID     string
	Name   string
	State  string // "running", "exited" and so on, as the daemon says it
	Labels map[string]string
}

// Containers lists every container.
func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	var list []struct {
		ID     string `json:"Id"`
		Names  []string
		State  string
		Labels map[string]string
	}
	body, _, err := c.get(ctx, "/containers/json?all=1")
	if err == nil {
		err = json.Unmarshal(body, &list)
	}
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	containers := make([]Container, len(list))
	for i, l := range list {
		containers[i] = Container{ID: l.ID, Name: ownName(l.Names), State: l.State, Labels: l.Labels}
	}
	return containers, nil
}

// ownName picks the name of the container among those the daemon lists, which all
// start with a slash. The others come from legacy links and hold a second one.
func ownName(names []string) string {
	for _, name := range names {
		if name = strings.TrimPrefix(name, "/"); !strings.Contains(name, "/") {
			return name
		}
	}
	return ""
}

// Logs returns the last 500 log entries of a container as dated lines, oldest
// first, standard output and error together. A TTY line keeps its carriage return.
func (c *Client) Logs(ctx context.Context, id string) ([]parser.Line, error) {
	return c.lines(ctx, id, "tail=500")
}

// History returns the lines the container logged since a time, in the same way.
// Only the last 10000 of them, or fewer when those are too large to hold.
func (c *Client) History(ctx context.Context, id string, since time.Time) ([]parser.Line, error) {
	for tail := 10000; ; tail /= 2 {
		// The daemon takes whole seconds (Engine API, ContainerLogs).
		lines, err := c.lines(ctx, id, fmt.Sprintf("since=%d&tail=%d", max(0, since.Unix()), tail))
		if tail == 1 || !errors.Is(err, errTooLarge) {
			return lines, err
		}
	}
}

func (c *Client) lines(ctx context.Context, id, query string) ([]parser.Line, error) {
	body, contentType, err := c.get(ctx, logsPath(id, query))
	if err == nil && contentType == multiplexed {
		body, err = io.ReadAll(&demultiplexer{stream: bytes.NewReader(body)})
	}
	if err != nil {
		return nil, fmt.Errorf("logs of %s: %w", id, err)
	}
	if len(body) == 0 {
		return nil, nil
	}
	var lines []parser.Line
	for _, text := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		lines = append(lines, dated(text))
	}
	return lines, nil
}

// Follow gives emit the last 200 lines of the log of a container, then each new
// one, until the log ends, ctx is over or emit fails.
func (c *Client) Follow(ctx context.Context, id string, emit func(parser.Line) error) error {
	if err := c.follow(ctx, id, emit); err != nil {
		return fmt.Errorf("follow %s: %w", id, err)
	}
	return nil
}

func (c *Client) follow(ctx context.Context, id string, emit func(parser.Line) error) error {
	res, err := send(ctx, c.stream, http.MethodGet, logsPath(id, "follow=1&tail=200"))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var log io.Reader = res.Body
	if res.Header.Get("Content-Type") == multiplexed {
		log = &demultiplexer{stream: res.Body}
	}
	lines := bufio.NewScanner(log)
	lines.Buffer(nil, maxLine)
	for lines.Scan() {
		if err := emit(dated(lines.Text())); err != nil {
			return err
		}
	}
	return lines.Err()
}

// The daemon says which format it sends (API 1.42 and later).
const multiplexed = "application/vnd.docker.multiplexed-stream"

// logsPath is the path of the dated log of a container, both outputs together.
func logsPath(id, query string) string {
	return "/containers/" + url.PathEscape(id) + "/logs?" + query + "&stderr=1&stdout=1&timestamps=1"
}

// dated splits off the timestamp the daemon puts before a line. A line without
// one is kept whole.
func dated(line string) parser.Line {
	stamp, text, _ := strings.Cut(line, " ")
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return parser.Line{Text: line}
	}
	return parser.Line{At: at, Text: text}
}

// demultiplexer reads the payloads of a multiplexed stream. Each frame is
// preceded by 8 bytes: the stream, 3 zeros and the big endian length of the payload.
type demultiplexer struct {
	stream io.Reader
	left   int64 // of the payload of the current frame
}

func (d *demultiplexer) Read(p []byte) (int, error) {
	const systemError = 3
	for d.left == 0 {
		var header [8]byte
		// EOF between two frames is the end of the log.
		if _, err := io.ReadFull(d.stream, header[:]); err != nil {
			return 0, err
		}
		d.left = int64(binary.BigEndian.Uint32(header[4:]))
		if header[0] == systemError {
			message, err := io.ReadAll(io.LimitReader(d.stream, min(d.left, 4096)))
			if err != nil {
				return 0, err
			}
			return 0, errors.New("daemon: " + string(message))
		}
	}
	n, err := d.stream.Read(p[:min(int64(len(p)), d.left)])
	d.left -= int64(n)
	if err == io.EOF && d.left > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// The actions on one container, named after their endpoint.

// Pause suspends the processes of a container.
func (c *Client) Pause(ctx context.Context, id string) error { return c.act(ctx, id, "pause") }

// Unpause resumes the processes of a paused container.
func (c *Client) Unpause(ctx context.Context, id string) error { return c.act(ctx, id, "unpause") }

// Restart stops a container and starts it again.
func (c *Client) Restart(ctx context.Context, id string) error { return c.act(ctx, id, "restart") }

// Stop stops a container. One already stopped is no error.
func (c *Client) Stop(ctx context.Context, id string) error { return c.act(ctx, id, "stop") }

// Start starts a container. One already started is no error.
func (c *Client) Start(ctx context.Context, id string) error { return c.act(ctx, id, "start") }

// act has no timeout of its own: stopping waits as long as the container is
// given to exit.
func (c *Client) act(ctx context.Context, id, action string) error {
	res, err := send(ctx, c.stream, http.MethodPost, "/containers/"+url.PathEscape(id)+"/"+action)
	if err != nil {
		return fmt.Errorf("%s %s: %w", action, id, err)
	}
	return res.Body.Close()
}

// send asks the daemon for path. The caller closes the body of the successful
// answer it returns.
func send(ctx context.Context, client *http.Client, method, path string) (*http.Response, error) {
	// The host is a placeholder: the transport always dials the socket.
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	// 204 is the success of an action, 304 says there was nothing to do.
	done := method == http.MethodPost &&
		(res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotModified)
	if res.StatusCode != http.StatusOK && !done {
		defer res.Body.Close()
		// A body that cannot be read leaves the status, which says enough.
		body, _ := io.ReadAll(io.LimitReader(res.Body, maxBody))
		return nil, statusError(res, body)
	}
	return res, nil
}

// get returns the body and the content type of a successful answer.
func (c *Client) get(ctx context.Context, path string) ([]byte, string, error) {
	res, err := send(ctx, c.http, http.MethodGet, path)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	switch {
	case err != nil:
		return nil, "", err
	case len(body) > maxBody:
		return nil, "", errTooLarge
	}
	return body, res.Header.Get("Content-Type"), nil
}

// StatusError is a request the daemon answered with a failure.
type StatusError struct {
	Code    int
	Message string // the status, and what the daemon says when it does
}

func (e *StatusError) Error() string { return e.Message }

// Summary is the sentence the page may be given about a failed read: what was not
// done and the status, never what the daemon said.
func Summary(what string, err error) string {
	var refused *StatusError
	if errors.As(err, &refused) {
		return fmt.Sprintf("%s: status %d", what, refused.Code)
	}
	return what
}

// statusError adds the message of the daemon to the status, when there is one.
func statusError(res *http.Response, body []byte) error {
	refused := &StatusError{Code: res.StatusCode, Message: res.Status}
	var answer struct{ Message string }
	if json.Unmarshal(body, &answer) == nil && answer.Message != "" {
		refused.Message += ": " + answer.Message
	}
	return refused
}
