// Command factowatch shows the live state of local software factories.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/EnO33/factowatch/internal/demo"
	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/github"
	"github.com/EnO33/factowatch/internal/parser"
	"github.com/EnO33/factowatch/internal/web"
)

// errUsage marks a command line mistake that has already been explained to the user.
var errUsage = errors.New("usage")

type config struct {
	listen     string
	dockerSock string
	watch      []string
	stuckAfter time.Duration
	demo       bool
	actions    bool
	repos      []string // those GitHub actions may touch
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch err := run(ctx, os.Args[1:], os.Stderr); {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errUsage):
		os.Exit(2)
	default:
		log.Fatalf("factowatch: %v", err)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	log.Printf("factowatch: listening on http://%s", ln.Addr())
	h, err := handler(ctx, cfg)
	if err != nil {
		return err
	}
	return serve(ctx, ln, h)
}

func parseFlags(args []string, stderr io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("factowatch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.listen, "listen", "127.0.0.1:8090", "`address` to serve on")
	fs.StringVar(&cfg.dockerSock, "docker-sock", "/var/run/docker.sock", "`path` of the Docker socket")
	fs.Func("watch", "`name` of a container that is a factory (repeatable)", func(name string) error {
		cfg.watch = append(cfg.watch, name)
		return nil
	})
	fs.DurationVar(&cfg.stuckAfter, "stuck-after", 45*time.Minute, "`delay` before a busy factory is stuck")
	fs.BoolVar(&cfg.demo, "demo", false, "show fake factories, without Docker")
	fs.BoolVar(&cfg.actions, "allow-actions", os.Getenv("FACTOWATCH_ALLOW_ACTIONS") == "1",
		"serve the write routes (also FACTOWATCH_ALLOW_ACTIONS=1)")

	addRepo := func(repo string) error {
		if parser.Repository(repo) == "" {
			return fmt.Errorf("%q is not owner/name", repo)
		}
		cfg.repos = append(cfg.repos, repo)
		return nil
	}
	fs.Func("repo", "`owner/name` of a repository GitHub actions may touch (repeatable, also FACTOWATCH_REPOS)", addRepo)
	for _, repo := range strings.FieldsFunc(os.Getenv("FACTOWATCH_REPOS"), func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if err := addRepo(repo); err != nil {
			fmt.Fprintf(stderr, "FACTOWATCH_REPOS: %v\n", err)
			return config{}, errUsage
		}
	}

	switch err := fs.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return config{}, err
	case err != nil:
		return config{}, errUsage
	case fs.NArg() > 0:
		fmt.Fprintf(stderr, "unexpected argument: %q\n", fs.Arg(0))
		return config{}, errUsage
	case cfg.stuckAfter <= 0:
		fmt.Fprintln(stderr, "--stuck-after must be positive")
		return config{}, errUsage
	}
	return cfg, nil
}

// handler answers for the factories of the Docker daemon named by cfg, or for
// the fake ones of the demo. The log streams end with ctx, so that they do not
// hold up the shutdown.
func handler(ctx context.Context, cfg config) (http.Handler, error) {
	watcher := factory.Watcher{
		Watch:      cfg.watch,
		StuckAfter: cfg.stuckAfter,
		Now:        time.Now,
	}
	var forge factory.Forge
	if cfg.demo {
		fake := demo.New(time.Now)
		watcher.Source, forge = fake, fake
	} else {
		client, err := github.New(cfg.repos, os.Getenv)
		if err != nil {
			return nil, err
		}
		watcher.Source, forge = docker.New(cfg.dockerSock), client
	}
	var act *web.Actions // nil: no write route
	if cfg.actions {
		watcher.Forge = forge
		act = &web.Actions{Do: watcher.Act, Halted: watcher.Halted, Review: watcher.Review}
	}
	return web.Handler(ctx, act, watcher.List, watcher.Tail, watcher.Timeline), nil
}

// newServer bounds how long a client may take, so that none holds a connection
// for ever.
func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
	}
}

// serve answers on ln until ctx is cancelled, then lets running requests finish.
func serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := newServer(h)
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(deadline); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
