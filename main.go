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

	"github.com/zekihan/go-commons/backup"
	"github.com/zekihan/go-commons/metrics"
	"github.com/zekihan/go-commons/middleware"
	"github.com/zekihan/go-commons/oidcauth"
	"github.com/zekihan/go-commons/utils"

	// IANA zones must resolve inside the distroless image.
	_ "time/tzdata"

	gclog "github.com/zekihan/go-commons/log"

	"github.com/zekihan/subscription-tracker/internal/config"
	"github.com/zekihan/subscription-tracker/internal/mcp"
	"github.com/zekihan/subscription-tracker/internal/rates"
	"github.com/zekihan/subscription-tracker/internal/server"
	"github.com/zekihan/subscription-tracker/internal/store"
	"github.com/zekihan/subscription-tracker/internal/tracker"
	"github.com/zekihan/subscription-tracker/web"
)

const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 120 * time.Second
	shutdownTimeout   = 10 * time.Second

	rateAgeMetric = "subscription_tracker_exchange_rate_age_seconds"
)

// fixedTime stops the app's clock. Only the build for the browser tests sets it.
var fixedTime string

func main() {
	err := run()
	if err != nil {
		slog.Error("Server failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(ctx)
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}

	loggerConfig := new(gclog.LoggerConfig)
	loggerConfig.Level = cfg.LogLevel
	gclog.InitLogger(loggerConfig)
	utils.LogVersionInfo(ctx)

	zone, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		return fmt.Errorf("load time zone: %w", err)
	}

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer st.Close()

	authSvc, err := newAuth(ctx, cfg, st)
	if err != nil {
		return err
	}

	webFS, err := web.DistFS()
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}

	clock, err := newClock(fixedTime)
	if err != nil {
		return err
	}

	fetcher := rates.New(st, cfg.ExchangeRatesURL, zone, clock)
	svc := tracker.NewService(st, zone, clock, fetcher)

	srv := server.New(server.Options{
		Auth: authSvc, Service: svc, MCP: mcp.NewHandler(svc), Web: webFS,
		Ping: func(r *http.Request) error { return st.DB().PingContext(r.Context()) },
	})
	registry := srv.MetricsRegistry()

	go pruneLoop(ctx, svc)
	go fetcher.Run(ctx, svc.Needs)
	go reportRateAge(ctx, fetcher, registry)

	if cfg.BackupDir != "" {
		go runBackups(ctx, cfg, st)
	}

	httpServer := new(http.Server)
	httpServer.Addr = cfg.ListenAddr
	httpServer.Handler = registry.Middleware(
		middleware.RecoverHandler(middleware.Logging(srv.Handler())),
	)
	httpServer.ReadHeaderTimeout = readHeaderTimeout
	httpServer.IdleTimeout = idleTimeout

	slog.InfoContext(ctx, "Listening", slog.String("addr", cfg.ListenAddr))

	if cfg.MetricsAddr != "" {
		slog.InfoContext(ctx, "Serving metrics", slog.String("addr", cfg.MetricsAddr))

		go serveMetrics(ctx, cfg.MetricsAddr, registry)
	}

	return serve(ctx, httpServer)
}

// newClock returns the clock that decides which day is today.
func newClock(fixed string) (func() time.Time, error) {
	if fixed == "" {
		return time.Now, nil
	}

	now, err := time.Parse(time.RFC3339, fixed)
	if err != nil {
		return nil, fmt.Errorf("parse fixed time: %w", err)
	}

	return func() time.Time { return now }, nil
}

func newAuth(
	ctx context.Context, cfg *config.Config, st *store.Store,
) (*oidcauth.Service[oidcauth.IdentityInfo], error) {
	authSvc, err := oidcauth.New(ctx, &oidcauth.Config[oidcauth.IdentityInfo]{
		Authorize: oidcauth.IdentityInfoAuthorize,
		//nolint:exhaustruct_v5,mnd // Set the prescribed timeout and keep the other client defaults.
		HTTPClient:        &http.Client{Timeout: 12 * time.Second},
		AppName:           "Subscription Tracker",
		SessionCookie:     "subscription_tracker_session",
		TransactionCookie: "subscription_tracker_oidc_tx",
		SuccessPath:       "/",
		PublicURL:         cfg.PublicURL,
		Issuer:            cfg.OIDCIssuer,
		ClientID:          cfg.OIDCClientID,
		ClientSecret:      cfg.OIDCClientSecret,
		OwnerSubject:      cfg.OwnerSubject,
		MCPClientID:       "",
		MCPClientIDs:      cfg.MCPClientIDs,
		MCPAudience:       cfg.MCPAudience,
		CookieInsecure:    cfg.CookieInsecure,
	}, st.DB())
	if err != nil {
		return nil, fmt.Errorf("init sign-in: %w", err)
	}

	return authSvc, nil
}

func runBackups(ctx context.Context, cfg *config.Config, st *store.Store) {
	err := backup.Run(
		ctx, st.DB(), cfg.BackupDir, cfg.BackupInterval, cfg.BackupKeep,
		backup.WithFilePrefix("subscription-tracker-"),
	)
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.ErrorContext(ctx, "Database backups stopped", slog.Any("error", err))
	}
}

// reportRateAge keeps the age of the newest exchange rate in a metric. The
// metric appears with the first stored rate.
func reportRateAge(ctx context.Context, fetcher *rates.Fetcher, registry *metrics.Registry) {
	const often = 15 * time.Second

	ticker := time.NewTicker(often)
	defer ticker.Stop()

	for {
		age, known, err := fetcher.Age(ctx)

		switch {
		case err != nil && ctx.Err() == nil:
			slog.ErrorContext(ctx, "Exchange rate age is unknown", slog.Any("error", err))
		case known:
			registry.Gauge(rateAgeMetric, nil).Set(age.Seconds())
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// serveMetrics runs the internal /metrics listener until ctx is canceled. It
// is never served on the public ingress.
func serveMetrics(ctx context.Context, addr string, registry *metrics.Registry) {
	err := registry.ListenAndServe(ctx, addr)
	if err != nil {
		slog.ErrorContext(ctx, "Metrics server failed", slog.Any("error", err))
	}
}

func serve(ctx context.Context, httpServer *http.Server) error {
	errCh := make(chan error, 1)

	go func() {
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}

		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	err := httpServer.Shutdown(shutdownCtx)
	if err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	return nil
}

func pruneLoop(ctx context.Context, svc *tracker.Service) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	for {
		err := svc.Prune(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "History pruning failed", slog.Any("error", err))
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
