// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli // import "miniflux.app/v2/internal/cli"

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/metric"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/worker"
)

func runScheduler(ctx context.Context, store *storage.Storage, pool *worker.Pool, lifecycle *sync.WaitGroup) {
	slog.Debug(`Starting background scheduler...`)

	lifecycle.Add(2)
	go func() {
		defer lifecycle.Done()
		feedScheduler(
			ctx,
			store,
			pool,
			config.Opts.PollingFrequency(),
			config.Opts.BatchSize(),
			config.Opts.PollingParsingErrorLimit(),
			config.Opts.PollingLimitPerHost(),
		)
	}()

	go func() {
		defer lifecycle.Done()
		cleanupScheduler(ctx, store, config.Opts.CleanupFrequency())
	}()
}

func feedScheduler(ctx context.Context, store *storage.Storage, pool *worker.Pool, frequency time.Duration, batchSize, errorLimit, limitPerHost int) {
	ticker := time.NewTicker(frequency)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			jobs, err := store.FetchSchedulerJobsContext(ctx, batchSize, errorLimit, limitPerHost)
			if ctx.Err() != nil {
				return
			}

			if err != nil {
				slog.Error("Unable to fetch jobs from database", slog.Any("error", err))
			} else if len(jobs) > 0 {
				slog.Debug("Feed URLs in this batch", slog.Any("feed_urls", jobs.FeedURLs()))
				if err := pool.PushContext(ctx, jobs); err != nil {
					return
				}
			}
		}
	}
}

func cleanupScheduler(ctx context.Context, store *storage.Storage, frequency time.Duration) {
	ticker := time.NewTicker(frequency)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCleanupTasksContext(ctx, store)
			if ctx.Err() != nil {
				return
			}
		}
	}
}

func runCleanupTasksContext(ctx context.Context, store *storage.Storage) {
	if n, err := store.CleanOldWebSessionsContext(ctx, config.Opts.CleanupRemoveSessionsInterval()); err != nil {
		slog.Error("Unable to clean old web sessions", slog.Any("error", err))
	} else {
		slog.Info("Sessions cleanup completed", slog.Int64("web_sessions_removed", n))
	}
	if ctx.Err() != nil {
		return
	}

	for _, task := range []struct {
		status string
		age    time.Duration
	}{
		{model.EntryStatusRead, config.Opts.CleanupArchiveReadInterval()},
		{model.EntryStatusUnread, config.Opts.CleanupArchiveUnreadInterval()},
	} {
		started := time.Now()
		if n, err := store.ArchiveEntriesContext(ctx, task.status, task.age, config.Opts.CleanupArchiveBatchSize()); err != nil {
			slog.Error("Unable to archive entries", slog.String("status", task.status), slog.Any("error", err))
		} else {
			slog.Info("Archiving entries completed", slog.String("status", task.status), slog.Int64("entries_archived", n))
			if config.Opts.HasMetricsCollector() {
				metric.ArchiveEntriesDuration.WithLabelValues(task.status).Observe(time.Since(started).Seconds())
			}
		}
		if ctx.Err() != nil {
			return
		}
	}

	if n, err := store.CleanupOrphanIconsContext(ctx); err != nil {
		slog.Error("Unable to clean orphan icons", slog.Any("error", err))
	} else {
		slog.Info("Orphan icons cleanup completed", slog.Int64("orphan_icons_removed", n))
	}
}
