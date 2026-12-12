package app

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/config"
	"github.com/bojinyuan00/aits/backend/internal/httpserver"
	"github.com/bojinyuan00/aits/backend/internal/migrations"
	"github.com/bojinyuan00/aits/backend/internal/relay"
	"github.com/bojinyuan00/aits/backend/internal/store"
	"github.com/bojinyuan00/aits/backend/internal/upstream"
)

func Serve(ctx context.Context, dsn string, cfg config.Config) error {
	log := cfg.Logger()
	pool, err := connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = pool.Close() }()
	db, err := store.New(pool)
	if err != nil {
		return err
	}
	version, err := migrations.Expected()
	if err != nil {
		return err
	}
	check := func(parent context.Context) bool {
		probe, cancel := context.WithTimeout(parent, min(cfg.DBOpTimeout, time.Second))
		defer cancel()
		return db.CheckVersion(probe, version) == nil
	}
	if !check(ctx) {
		return errors.New("database not ready or migration version mismatch")
	}
	if cfg.StartupSweep {
		sweep, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = db.Sweep(sweep)
		cancel()
		if err != nil {
			return err
		}
	}
	var stopping atomic.Bool
	target := cfg.Upstreams[0]
	client := upstream.New(target.BaseURL, target.Credential, cfg.UpstreamDialTimeout, cfg.TLSHandshakeTimeout)
	defer client.Close()
	handler := httpserver.Router(func(request context.Context) bool {
		return !stopping.Load() && check(request) && !stopping.Load()
	}, relay.New(cfg, db, client, log), log)
	srv := &http.Server{Addr: ":8080", Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	log.Info("gateway initialized", "migration_version", version)
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return errors.New("gateway listener failed")
	case <-ctx.Done():
		stopping.Store(true)
	}
	drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		_ = srv.Close()
		return errors.New("gateway shutdown failed")
	}
	if !errors.Is(<-done, http.ErrServerClosed) {
		return errors.New("gateway listener failed")
	}
	log.Info("gateway stopped")
	return nil
}

func Healthcheck(ctx context.Context) error {
	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/healthz", nil)
	if err != nil {
		return errors.New("cannot create health check")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("gateway unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		return errors.New("gateway not ready")
	}
	return nil
}
