package main

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// The pictures and documents the README points to are part of the repository.
func TestReadmeLinksToFilesThatExist(t *testing.T) {
	for _, target := range captures(t, read(t, "README.md"), `(?:\]\(|src="|srcset=")([^)"#]+)`) {
		if strings.Contains(target, "://") {
			continue
		}
		if _, err := os.Stat("../../" + target); err != nil {
			t.Errorf("README.md links to %s: %v", target, err)
		}
	}
}

// A broken SVG shows as a broken picture, with no other sign.
func TestPicturesOfTheReadmeAreWellFormed(t *testing.T) {
	for _, name := range captures(t, read(t, "README.md"), `(?:src|srcset)="([^"]+\.svg)"`) {
		if strings.Contains(name, "://") {
			continue
		}
		decoder := xml.NewDecoder(strings.NewReader(read(t, name)))
		for {
			if _, err := decoder.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Errorf("%s: %v", name, err)
				break
			}
		}
	}
}

func TestReadmeBadgeNamesTheGoOfTheModule(t *testing.T) {
	want := captures(t, read(t, "go.mod"), `(?m)^go (\S+)$`)[0]
	got := captures(t, read(t, "README.md"), `img\.shields\.io/badge/Go-([0-9.]+)-`)[0]
	if got != want {
		t.Errorf("README.md names Go %s, go.mod names %s", got, want)
	}
}
