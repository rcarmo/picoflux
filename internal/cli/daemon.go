// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli // import "miniflux.app/v2/internal/cli"

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/server"
	"miniflux.app/v2/internal/metric"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/systemd"
	"miniflux.app/v2/internal/worker"
)

const daemonShutdownTimeout = 5 * time.Second

func startDaemon(store *storage.Storage) {
	slog.Debug("Starting daemon...")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)

	lifecycleCtx, cancelLifecycle := context.WithCancel(context.Background())
	var lifecycle sync.WaitGroup
	pool := worker.NewPool(store, config.Opts.WorkerPoolSize())

	if config.Opts.HasSchedulerService() && !config.Opts.HasMaintenanceMode() {
		runScheduler(lifecycleCtx, store, pool, &lifecycle)
	}

	var httpServers []*http.Server
	var certReloadFn func()
	if config.Opts.HasHTTPService() {
		httpServers, certReloadFn = server.StartWebServer(store, pool)
	}

	if config.Opts.HasMetricsCollector() {
		collector := metric.NewCollector(store, config.Opts.MetricsRefreshInterval())
		lifecycle.Add(1)
		go func() {
			defer lifecycle.Done()
			collector.GatherStorageMetrics(lifecycleCtx)
		}()
	}

	if systemd.HasNotifySocket() {
		slog.Debug("Sending readiness notification to Systemd")
		if err := systemd.SdNotify(systemd.SdNotifyReady); err != nil {
			slog.Error("Unable to send readiness notification to systemd", slog.Any("error", err))
		}

		if config.Opts.HasWatchdog() && systemd.HasSystemdWatchdog() {
			slog.Debug("Activating Systemd watchdog")
			lifecycle.Add(1)
			go func() {
				defer lifecycle.Done()
				runSystemdWatchdog(lifecycleCtx, store)
			}()
		}
	}

	for {
		select {
		case <-stop:
			slog.Debug("Shutting down the process")
			cancelLifecycle()
			pool.Stop()

			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), daemonShutdownTimeout)
			defer shutdownCancel()

			if len(httpServers) > 0 {
				slog.Debug("Shutting down HTTP servers...")
				for _, srv := range httpServers {
					if srv != nil {
						if err := srv.Shutdown(shutdownCtx); err != nil {
							slog.Warn("Graceful HTTP server shutdown failed; forcing connections closed",
								slog.Any("error", err),
								slog.String("addr", srv.Addr),
							)
							if closeErr := srv.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
								slog.Error("HTTP server close error", slog.Any("error", closeErr), slog.String("addr", srv.Addr))
							}
						}
					}
				}
				slog.Debug("All HTTP servers shut down.")
			} else {
				slog.Debug("No HTTP servers to shut down.")
			}

			if err := waitLifecycle(shutdownCtx, &lifecycle); err != nil {
				slog.Warn("Lifecycle shutdown did not complete before deadline", slog.Any("error", err))
			}

			slog.Debug("Shutting down worker pool...")
			if err := pool.ShutdownContext(shutdownCtx); err != nil {
				slog.Warn("Worker pool shutdown did not complete before deadline", slog.Any("error", err))
			} else {
				slog.Debug("Worker pool shut down.")
			}

			slog.Debug("Process gracefully stopped")
			return

		case <-reload:
			slog.Info("Received SIGHUP, reloading TLS certificates")
			if certReloadFn != nil {
				certReloadFn()
			}
		}
	}
}

func runSystemdWatchdog(ctx context.Context, store *storage.Storage) {
	interval, err := systemd.WatchdogInterval()
	if err != nil {
		slog.Error("Unable to get watchdog interval from systemd", slog.Any("error", err))
		return
	}
	if interval <= 0 {
		slog.Error("Invalid Systemd watchdog interval", slog.Duration("interval", interval))
		return
	}

	ticker := time.NewTicker(interval / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := store.PingContext(ctx); err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Error("Unable to ping database", slog.Any("error", err))
			} else if err := systemd.SdNotify(systemd.SdNotifyWatchdog); err != nil {
				slog.Error("Unable to send Systemd watchdog notification", slog.Any("error", err))
			}
		}
	}
}

func waitLifecycle(ctx context.Context, wg *sync.WaitGroup) error {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
