package docker

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// FuzzDemultiplexer gives the frame decoder any bytes: it never gives more than
// it got, and how the bytes arrive changes nothing. The same bytes, sent as one
// frame, come out as they were.
func FuzzDemultiplexer(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte(frame(1, "out\n")))
	f.Add([]byte(frame(2, "") + frame(1, "after an empty one")))
	f.Add([]byte(frame(3, "the daemon failed")))
	f.Add([]byte(frame(1, "cut short")[:10]))
	f.Add([]byte{1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff, 'a'})
	f.Fuzz(func(t *testing.T, data []byte) {
		decode := func(stream io.Reader) ([]byte, string) {
			out, err := io.ReadAll(&demultiplexer{stream: stream})
			if err != nil {
				return out, err.Error()
			}
			return out, ""
		}
		out, failed := decode(bytes.NewReader(data))
		if len(out) > len(data) {
			t.Errorf("%d bytes out of %d", len(out), len(data))
		}
		slow, slowFailed := decode(iotest.OneByteReader(bytes.NewReader(data)))
		if !bytes.Equal(out, slow) || failed != slowFailed {
			t.Errorf("one byte at a time: %q %q, want %q %q", slow, slowFailed, out, failed)
		}
		if back, failed := decode(strings.NewReader(frame(1, string(data)))); !bytes.Equal(back, data) || failed != "" {
			t.Errorf("one frame: %q %q, want %q", back, failed, data)
		}
	})
}
