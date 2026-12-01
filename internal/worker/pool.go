// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package worker // import "miniflux.app/v2/internal/worker"

import (
	"context"
	"sync"

	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
)

// Pool manages a set of background workers that process feed refresh jobs.
type Pool struct {
	queue    chan model.Job
	done     chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	shutdown sync.Once

	mu      sync.Mutex
	pending map[int64]int
}

// Push sends a list of jobs to the queue.
//
// Push is safe to call from a detached goroutine: if the pool is shut down
// while jobs are still being enqueued, it stops sending instead of panicking on
// a closed channel. (The queue is never closed; workers stop via the done
// channel.)
func (p *Pool) Push(jobs model.JobList) {
	_ = p.PushContext(context.Background(), jobs)
}

// PushContext suppresses duplicate scheduler jobs while preserving explicit
// manual refresh requests even when a scheduled job is queued or in flight.
func (p *Pool) PushContext(ctx context.Context, jobs model.JobList) error {
	for _, job := range jobs {
		if !p.reserve(job.FeedID, job.Scheduled) {
			continue
		}

		select {
		case p.queue <- job:
		case <-p.done:
			p.complete(job.FeedID)
			return context.Canceled
		case <-ctx.Done():
			p.complete(job.FeedID)
			return ctx.Err()
		}
	}
	return nil
}

// Shutdown signals all workers to stop and waits for in-flight jobs to finish.
// It is idempotent and safe to call concurrently with Push.
func (p *Pool) Shutdown() {
	_ = p.ShutdownContext(context.Background())
}

// ShutdownContext stops accepting new jobs and waits for active workers, bounded
// by ctx. It is safe to call concurrently with PushContext.
func (p *Pool) ShutdownContext(ctx context.Context) error {
	p.Stop()

	finished := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(finished)
	}()

	select {
	case <-finished:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Stop cancels active work and closes admission without waiting. ShutdownContext
// performs the bounded join afterward.
func (p *Pool) Stop() {
	p.shutdown.Do(func() {
		if p.cancel != nil {
			p.cancel()
		}
		close(p.done)
	})
}

// NewPool creates a pool of background workers.
func NewPool(store *storage.Storage, nbWorkers int) *Pool {
	workerCtx, cancel := context.WithCancel(context.Background())
	workerPool := &Pool{
		queue:   make(chan model.Job),
		done:    make(chan struct{}),
		ctx:     workerCtx,
		cancel:  cancel,
		pending: make(map[int64]int),
	}

	for i := range nbWorkers {
		workerPool.wg.Add(1)
		worker := &worker{id: i, store: store}
		go worker.Run(workerPool)
	}

	return workerPool
}

func (p *Pool) reserve(feedID int64, scheduled bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if scheduled && p.pending[feedID] > 0 {
		return false
	}
	p.pending[feedID]++
	return true
}

func (p *Pool) complete(feedID int64) {
	p.mu.Lock()
	if p.pending[feedID] <= 1 {
		delete(p.pending, feedID)
	} else {
		p.pending[feedID]--
	}
	p.mu.Unlock()
}
