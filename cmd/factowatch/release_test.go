package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// release runs the release script with a docker and a gh that only record how
// they are called, and returns those calls and the directory of the binaries.
func release(t *testing.T, args ...string) (calls, dist string, err error) {
	t.Helper()
	bin, dist := t.TempDir(), t.TempDir()
	record := filepath.Join(bin, "calls")
	for _, name := range []string{"docker", "gh"} {
		fake := "#!/bin/sh\necho \"" + name + " $*\" >>'" + record + "'\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", append([]string{"scripts/release.sh"}, args...)...)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"DIST="+dist, "IMAGE=ghcr.io/owner/factowatch", "SOURCE=https://example.com/repo")
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	recorded, readErr := os.ReadFile(record)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	return string(recorded), dist, err
}

func TestRelease(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		want, without []string
	}{
		{
			name:    "a dry run publishes nothing",
			args:    []string{"v1.2.3"},
			want:    []string{"--platform linux/amd64,linux/arm64", "--tag ghcr.io/owner/factowatch:1.2.3 "},
			without: []string{"--push", "gh "},
		},
		{
			name:    "a version publishes the image and the binaries",
			args:    []string{"v1.2.3", "--push"},
			want:    []string{"--push", "factowatch:1.2.3 ", "factowatch:latest ", "gh release create v1.2.3 ", "SHA256SUMS"},
			without: []string{"--prerelease"},
		},
		{
			name:    "a pre-release does not become the latest",
			args:    []string{"v1.2.3-rc.1", "--push"},
			want:    []string{"factowatch:1.2.3-rc.1 ", "--prerelease"},
			without: []string{":latest"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls, dist, err := release(t, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.want {
				if !strings.Contains(calls, want) {
					t.Errorf("calls lack %q:\n%s", want, calls)
				}
			}
			for _, unwanted := range tt.without {
				if strings.Contains(calls, unwanted) {
					t.Errorf("calls hold %q:\n%s", unwanted, calls)
				}
			}
			entries, err := os.ReadDir(dist)
			if err != nil {
				t.Fatal(err)
			}
			var files []string
			for _, e := range entries {
				files = append(files, e.Name())
			}
			version := strings.TrimPrefix(tt.args[0], "v")
			want := []string{"SHA256SUMS"}
			for _, platform := range []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"} {
				want = append(want, "factowatch_"+version+"_"+platform+".tar.gz")
			}
			if !slices.Equal(files, want) {
				t.Errorf("files = %q, want %q", files, want)
			}
		})
	}
}

func TestReleaseRefusesWhatItCannotPublish(t *testing.T) {
	for _, args := range [][]string{{}, {"main"}, {"v1.2"}, {"v1.2.3+build"}, {"v1.2.3", "--psuh"}} {
		calls, _, err := release(t, args...)
		if err == nil || calls != "" {
			t.Errorf("release.sh %q: error %v, calls %q; want an error and no call", args, err, calls)
		}
	}
}
