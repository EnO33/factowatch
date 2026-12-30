package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		listen string
		err    error
	}{
		{"loopback by default", nil, "127.0.0.1:8080", nil},
		{"listen", []string{"--listen", "127.0.0.1:9000"}, "127.0.0.1:9000", nil},
		{"help", []string{"-h"}, "", flag.ErrHelp},
		{"unknown flag", []string{"--nope"}, "", errUsage},
		{"stray argument", []string{"serve"}, "", errUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := parseFlags(tt.args, io.Discard)
			if !errors.Is(err, tt.err) || cfg.listen != tt.listen {
				t.Errorf("got %q, %v, want %q, %v", cfg.listen, err, tt.listen, tt.err)
			}
		})
	}
}

func TestServeUntilCancelled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, ln) }()

	res, err := http.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve: %v", err)
	}
}

func TestServeReportsListenerFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if err := serve(context.Background(), ln); !errors.Is(err, net.ErrClosed) {
		t.Errorf("got %v, want %v", err, net.ErrClosed)
	}
}

func TestRunRejectsBadAddress(t *testing.T) {
	err := run(context.Background(), []string{"--listen", "nonsense"}, io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "listen: ") {
		t.Errorf("got %v", err)
	}
}
