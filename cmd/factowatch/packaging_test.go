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

// An image from scratch holds no certificate: without a bundle, every request to
// GitHub fails.
func TestImageTrustsTheCertificatesGitHubUses(t *testing.T) {
	_, final, _ := strings.Cut(read(t, "Dockerfile"), "FROM scratch")
	captures(t, final, `(?m)^COPY --from=build (/etc/ssl/certs/ca-certificates\.crt) /etc/ssl/certs/$`)
}

// Compose turns nothing on by itself: the settings of the actions, tokens
// included, come from a file the owner creates.
func TestComposeIsReadOnlyUnlessTheOwnerSaysSo(t *testing.T) {
	compose := read(t, "compose.yaml")
	captures(t, compose, `(?m)^    env_file:\n      - path: (factowatch\.env)\n        required: false$`)
	for _, line := range strings.Split(compose, "\n") {
		code, _, _ := strings.Cut(line, "#")
		for _, word := range []string{"environment:", "allow-actions", "FACTOWATCH_ALLOW_ACTIONS", "TOKEN"} {
			if strings.Contains(code, word) {
				t.Errorf("compose.yaml sets %q: %s", word, line)
			}
		}
	}
}

// That file holds tokens: Git must not take it.
func TestSettingsFileIsIgnoredByGit(t *testing.T) {
	captures(t, read(t, ".gitignore"), `(?m)^(factowatch\.env)$`)
}

// The example shows the settings the README tells to write, none of them on.
func TestExampleDocumentsTheActionsWithoutTurningThemOn(t *testing.T) {
	example := read(t, ".env.example")
	for _, name := range []string{"FACTOWATCH_ALLOW_ACTIONS", "FACTOWATCH_REPOS", "FACTOWATCH_GITHUB_TOKEN_OWNER"} {
		captures(t, example, `(?m)^# (`+name+`)=`)
		if regexp.MustCompile(`(?m)^\s*` + name + `=`).MatchString(example) {
			t.Errorf(".env.example sets %s", name)
		}
	}
}
