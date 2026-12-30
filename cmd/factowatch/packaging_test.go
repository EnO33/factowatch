package main

import (
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

// read returns a file of the repository root.
func read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile("../../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// captures returns the first group of every match of pattern, and fails on none.
func captures(t *testing.T, content, pattern string) []string {
	t.Helper()
	var found []string
	for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(content, -1) {
		found = append(found, m[1])
	}
	if len(found) == 0 {
		t.Fatalf("nothing matches %q", pattern)
	}
	return found
}

func TestComposePublishesOnLoopbackOnly(t *testing.T) {
	compose := read(t, "compose.yaml")
	ports := captures(t, compose, `(?m)^\s+ports:\n((?:\s+- .*\n)+)`)
	for _, list := range ports {
		for _, port := range captures(t, list, `- (.*)`) {
			if !strings.HasPrefix(port, `"127.0.0.1:`) {
				t.Errorf("port %s is not published on 127.0.0.1 only", port)
			}
		}
	}
	if strings.Contains(compose, "network_mode") {
		t.Error("network_mode would bypass the published ports")
	}
}

func TestImageBuildsWithTheGoOfTheModule(t *testing.T) {
	want := captures(t, read(t, "go.mod"), `(?m)^go (\S+)$`)[0]
	got := captures(t, read(t, "Dockerfile"), `(?m)^FROM (?:--platform=\S+ )?golang:([0-9.]+)`)[0]
	if got != want {
		t.Errorf("Dockerfile builds with Go %s, go.mod names %s", got, want)
	}
}

// The port mapping of a container cannot reach a server listening on loopback.
func TestImageListensOnEveryInterfaceOfTheContainer(t *testing.T) {
	entry := captures(t, read(t, "Dockerfile"), `(?m)^ENTRYPOINT \[(.*)\]$`)[0]
	var args []string
	for _, quoted := range strings.Split(entry, ",")[1:] {
		args = append(args, strings.Trim(quoted, ` "`))
	}
	cfg, err := parseFlags(args, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags(%q): %v", args, err)
	}
	if cfg.listen != "0.0.0.0:8080" {
		t.Errorf("listen = %q, want 0.0.0.0:8080", cfg.listen)
	}
}

// The checkout may hold a .env with tokens: only the sources reach the build.
func TestBuildContextHoldsOnlyTheSources(t *testing.T) {
	got := strings.Fields(read(t, ".dockerignore"))
	if want := "* !go.mod !cmd !internal"; strings.Join(got, " ") != want {
		t.Errorf(".dockerignore = %q, want %q", got, want)
	}
}
