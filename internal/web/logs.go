package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

// escapes matches the ANSI escape sequences: control, operating system command
// and short ones, in their escape or one byte form, then an escape character on
// its own and any other C1 control, which a terminal may obey.
var escapes = regexp.MustCompile(`(?:\x1b\[|\x{9b})[0-?]*[ -/]*[@-~]|` +
	`(?:\x1b\]|\x{9d})[^\x07\x1b\x{9c}]*(?:\x07|\x1b\\|\x{9c})?|` +
	`\x1b(?:[ -/]*[0-~])?|[\x{80}-\x{9f}]`)

// writeTimeout bounds one write to a reader of a stream.
const writeTimeout = 10 * time.Second

// logStream sends the log of a factory as Server-Sent Events: a message per
// line, then the event "end", or "broken" when the log cannot be read further.
func logStream(shutdown context.Context, open Opener) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		tail, err := open(r.Context(), id)
		switch {
		case errors.Is(err, factory.ErrUnknown):
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		case err != nil:
			log.Printf("factowatch: logs of %q: %v", id, err)
			http.Error(w, "cannot read the logs", http.StatusBadGateway)
			return
		}
		// The stream ends when the reader leaves or the server shuts down.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(shutdown, cancel)()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		out := http.NewResponseController(w)
		// The stream has no end to wait for: each write has its own deadline
		// instead of the one of the server, and waiting for a line has none.
		send := func(event string) error {
			if err := out.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return err
			}
			if _, err := io.WriteString(w, event); err != nil {
				return err
			}
			if err := out.Flush(); err != nil {
				return err
			}
			if err := out.SetWriteDeadline(time.Time{}); !errors.Is(err, http.ErrNotSupported) {
				return err
			}
			return nil
		}
		// Sent at once, so that the reader knows the stream is open.
		if err := send(""); err != nil {
			return // the reader is gone: there is nobody to tell
		}
		err = tail(ctx, func(line parser.Line) error {
			text := escapes.ReplaceAllString(strings.TrimSuffix(line.Text, "\r"), "")
			// JSON keeps the text on one line: it cannot forge an event.
			data, err := json.Marshal(struct {
				At    time.Time `json:"at,omitzero"`
				Text  string    `json:"text"`
				Level string    `json:"level,omitempty"`
			}{line.At, text, parser.Level(parser.Line{At: line.At, Text: text})})
			if err != nil {
				return fmt.Errorf("encode a line: %w", err)
			}
			return send("data: " + string(data) + "\n\n")
		})
		// When ctx is over there is nobody left to tell.
		if ctx.Err() != nil {
			return
		}
		end := "end"
		if err != nil {
			log.Printf("factowatch: logs of %q: %v", id, err)
			end = "broken"
		}
		// A failed write means the reader is gone.
		_ = send("event: " + end + "\ndata:\n\n")
	}
}
