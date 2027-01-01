package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

//go:generate bash scripts/fetch-offidia.sh
//go:embed offidia.lock
var editorLock string

var upstream, _, _ = strings.Cut(editorLock, " ")

var (
	version  = "dev"
	revision = "unknown"
)

func shortRevision() string {
	return revision[:min(len(revision), 12)]
}

func logReady(log *slog.Logger, c config, addr string) {
	auth := "basic"
	if c.anonymous {
		auth = "none"
	}
	log.Info("notebook ready", "version", version, "revision", shortRevision(),
		"offidia", upstream, "listen", addr, "auth", auth,
		"max_size", fmt.Sprintf("%dMiB", c.limit>>20), "backup", true)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("offidia failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "version":
			fmt.Printf("offidia-server %s (%s)\noffidia %s\n", version, shortRevision(), upstream)
			return nil
		case "health":
			client := http.Client{
				Timeout:       3 * time.Second,
				Transport:     &http.Transport{},
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
			res, err := client.Get("http://127.0.0.1:8080/healthz")
			if err != nil {
				return err
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				return errors.New("unhealthy")
			}
			return nil
		}
	}
	if len(os.Args) != 1 {
		return errors.New("usage: offidia [health|version]")
	}
	c, err := configure()
	if err != nil {
		return err
	}
	if c.anonymous {
		slog.Warn("authentication disabled; anyone with access can replace executable HTML", "allowed_hosts", len(c.allowedHosts))
	}
	data, err := initialize("/data")
	if err != nil {
		return err
	}
	defer data.dir.Close()

	srv := http.Server{
		Addr:              "0.0.0.0:8080",
		Handler:           &server{config: c, data: data, uploads: make(chan struct{}, 2)},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      6 * time.Minute,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	logReady(slog.Default(), c, srv.Addr)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		limit, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		return srv.Shutdown(limit)
	}
}
