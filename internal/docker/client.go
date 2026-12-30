// Package docker reads containers and their logs from the Docker Engine API.
// It only ever sends GET requests: the socket grants control of the host.
package docker

import (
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

// Client talks to the daemon behind a unix socket.
type Client struct {
	http *http.Client
}

// New returns a client of the daemon listening on socket. It does not connect.
func New(socket string) *Client {
	return &Client{&http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socket)
			},
		},
	}}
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
	body, contentType, err := c.get(ctx, "/containers/"+url.PathEscape(id)+"/logs?stderr=1&stdout=1&tail=500&timestamps=1")
	// The daemon says which format it sends (API 1.42 and later).
	if err == nil && contentType == "application/vnd.docker.multiplexed-stream" {
		body, err = demultiplex(body)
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

// demultiplex joins the payloads of a multiplexed stream. Each frame is preceded
// by 8 bytes: the stream, 3 zeros and the big endian length of the payload.
func demultiplex(stream []byte) ([]byte, error) {
	const header, systemError = 8, 3
	var out bytes.Buffer
	for len(stream) > 0 {
		if len(stream) < header {
			return nil, io.ErrUnexpectedEOF
		}
		kind, size := stream[0], binary.BigEndian.Uint32(stream[4:header])
		stream = stream[header:]
		if uint64(size) > uint64(len(stream)) {
			return nil, io.ErrUnexpectedEOF
		}
		if kind == systemError {
			return nil, errors.New("daemon: " + string(stream[:size]))
		}
		out.Write(stream[:size])
		stream = stream[size:]
	}
	return out.Bytes(), nil
}

// get returns the body and the content type of a successful answer.
func (c *Client) get(ctx context.Context, path string) ([]byte, string, error) {
	// The host is a placeholder: the transport always dials the socket.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	switch {
	case err != nil:
		return nil, "", err
	case res.StatusCode != http.StatusOK:
		return nil, "", statusError(res.Status, body)
	case len(body) > maxBody:
		return nil, "", errTooLarge
	}
	return body, res.Header.Get("Content-Type"), nil
}

// statusError adds the message of the daemon to the status, when there is one.
func statusError(status string, body []byte) error {
	var answer struct{ Message string }
	if json.Unmarshal(body, &answer) != nil || answer.Message == "" {
		return errors.New(status)
	}
	return errors.New(status + ": " + answer.Message)
}
