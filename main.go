package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const upstream = "1.4.326"

var version = "dev"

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
			fmt.Println("offidia-server", version, "Offidia", upstream)
			return nil
		case "health":
			client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
	slog.Info("notebook ready", "version", version, "offidia", upstream, "listen", "0.0.0.0:8080")
	srv := http.Server{Addr: "0.0.0.0:8080", Handler: &server{config: c, data: data, uploads: make(chan struct{}, 2)}, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Minute, WriteTimeout: 6 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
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
