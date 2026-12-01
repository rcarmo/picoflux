// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package worker // import "miniflux.app/v2/internal/worker"

import (
	"context"
	"log/slog"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/metric"
	"miniflux.app/v2/internal/model"
	feedHandler "miniflux.app/v2/internal/reader/handler"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/urllib"
)

type worker struct {
	id    int
	store *storage.Storage
}

// Run processes feed refresh jobs from the queue until the pool is shut down.
func (w *worker) Run(pool *Pool) {
	defer pool.wg.Done()

	slog.Debug("Worker started",
		slog.Int("worker_id", w.id),
	)

	for {
		var job model.Job
		select {
		case <-pool.done:
			return
		case job = <-pool.queue:
		}
		// A send and shutdown can become ready simultaneously. Prefer
		// cancellation so a job handed off during shutdown never starts.
		select {
		case <-pool.done:
			pool.complete(job.FeedID)
			return
		default:
		}

		slog.Debug("Job received by worker",
			slog.Int("worker_id", w.id),
			slog.Int64("user_id", job.UserID),
			slog.Int64("feed_id", job.FeedID),
			slog.String("feed_url", urllib.RedactedURL(job.FeedURL)),
		)

		startTime := time.Now()
		workerCtx := pool.ctx
		if workerCtx == nil {
			workerCtx = context.Background()
		}
		var localizedError *locale.LocalizedErrorWrapper
		if job.Scheduled {
			localizedError = feedHandler.RefreshScheduledFeedContext(workerCtx, w.store, job.UserID, job.FeedID)
		} else {
			localizedError = feedHandler.RefreshFeedContext(workerCtx, w.store, job.UserID, job.FeedID, false)
		}
		pool.complete(job.FeedID)

		if config.Opts.HasMetricsCollector() {
			status := metric.StatusSuccess
			if localizedError != nil {
				status = metric.StatusError
			}
			metric.BackgroundFeedRefreshDuration.WithLabelValues(status).Observe(time.Since(startTime).Seconds())
		}
	}
}
