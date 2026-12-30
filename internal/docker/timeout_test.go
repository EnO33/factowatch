package docker

import "testing"

// A daemon that stops answering must not hold a read for ever. Followed logs and
// actions use the other client, ended by the context of the caller.
func TestReadsHaveATimeout(t *testing.T) {
	if New("/nowhere.sock").http.Timeout <= 0 {
		t.Error("no timeout on reads")
	}
}
