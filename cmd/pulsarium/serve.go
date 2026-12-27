package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/arthurforster/pulsarium/internal/config"
	"github.com/arthurforster/pulsarium/internal/mcpserver"
	"github.com/arthurforster/pulsarium/internal/oauth"
	"github.com/arthurforster/pulsarium/internal/people"
	"github.com/arthurforster/pulsarium/internal/web"
)

const (
	shutdownTimeout    = 5 * time.Second
	healthcheckTimeout = 4 * time.Second
)

// serve runs the service until ctx is canceled. It returns after all its
// goroutines have ended.
func serve(ctx context.Context, cfg config.Config) error {
	cfg, err := people.Prepare(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	reg, err := people.Open(ctx, cfg, syncerOptions...)
	if err != nil {
		return err
	}
	apps := oauth.New(reg, time.Now)
	pages := &web.Server{Version: version, People: reg, Apps: apps, Assets: web.Assets()}
	server := &http.Server{
		Handler:           mcpserver.NewHandler(version, reg, apps, reg.Owner().Store.Reader().PingContext, reg.Register, apps.Register, pages.Register),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		cancel()
		return errors.Join(err, reg.Close())
	}
	slog.Info("service started", "version", version, "address", listener.Addr().String(), "syncs_per_day", cfg.Schedule.Len())
	if err := reg.Owner().Syncer.Ready(ctx); err != nil {
		slog.Warn("no syncs with a cloud", "cause", err)
	}

	reg.RunSchedules()
	var wg sync.WaitGroup
	failed := make(chan error, 1)
	wg.Go(func() { failed <- server.Serve(listener) }) // Ends with Shutdown.

	select {
	case err = <-failed:
	case <-ctx.Done():
	}
	cancel()
	graceful, done := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer done()
	err = errors.Join(err, server.Shutdown(graceful))
	wg.Wait()
	pages.Wait()
	return errors.Join(err, reg.Close())
}

// healthcheck asks the service on this machine for its health.
func healthcheck(ctx context.Context, listen string) error {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("LISTEN: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()
	url := "http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("service answered %s", resp.Status)
	}
	return nil
}
