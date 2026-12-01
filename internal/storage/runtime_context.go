// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"fmt"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/urllib"
)

func (s *Storage) CountUsersContext(ctx context.Context) (int, error) {
	var result int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&result); err != nil {
		return 0, fmt.Errorf("storage: unable to count users: %w", err)
	}
	return result, nil
}

func (s *Storage) CountAllFeedsContext(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT disabled, count(*) FROM feeds GROUP BY disabled`)
	if err != nil {
		return nil, fmt.Errorf("storage: unable to count feeds: %w", err)
	}
	defer rows.Close()
	results := map[string]int64{"enabled": 0, "disabled": 0, "total": 0}
	for rows.Next() {
		var disabled bool
		var count int64
		if err := rows.Scan(&disabled, &count); err != nil {
			return nil, fmt.Errorf("storage: unable to scan feed count: %w", err)
		}
		if disabled {
			results["disabled"] = count
		} else {
			results["enabled"] = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: unable to iterate feed counts: %w", err)
	}
	results["total"] = results["disabled"] + results["enabled"]
	return results, nil
}

func (s *Storage) CountAllFeedsWithErrorsContext(ctx context.Context) (int, error) {
	limit := config.Opts.PollingParsingErrorLimit()
	if limit <= 0 {
		limit = 1
	}
	var result int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM feeds WHERE parsing_error_count >= $1`, limit).Scan(&result); err != nil {
		return 0, fmt.Errorf("storage: unable to count feeds with errors: %w", err)
	}
	return result, nil
}

func (s *Storage) CountAllEntriesContext(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, count(*) FROM entries GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("storage: unable to count entries: %w", err)
	}
	defer rows.Close()
	results := map[string]int64{model.EntryStatusUnread: 0, model.EntryStatusRead: 0}
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("storage: unable to scan entry count: %w", err)
		}
		results[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: unable to iterate entry counts: %w", err)
	}
	results["total"] = results[model.EntryStatusUnread] + results[model.EntryStatusRead]
	return results, nil
}

func (s *Storage) CleanOldWebSessionsContext(ctx context.Context, interval time.Duration) (int64, error) {
	days := max(int(interval/(24*time.Hour)), 1)
	result, err := s.db.ExecContext(ctx, `DELETE FROM web_sessions WHERE created_at < datetime('now', $1)`, fmt.Sprintf("-%d days", days))
	if err != nil {
		return 0, fmt.Errorf(`store: unable to clean old web sessions: %v`, err)
	}
	n, _ := result.RowsAffected()
	return n, nil
}

func (s *Storage) CleanupOrphanIconsContext(ctx context.Context) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM icons WHERE NOT EXISTS (SELECT 1 FROM feed_icons WHERE feed_icons.icon_id = icons.id)`)
	if err != nil {
		return 0, fmt.Errorf(`store: unable to clean orphan icons: %v`, err)
	}
	n, _ := result.RowsAffected()
	return n, nil
}

func (s *Storage) ArchiveEntriesContext(ctx context.Context, status string, interval time.Duration, limit int) (int64, error) {
	if interval < 0 || limit <= 0 {
		return 0, nil
	}
	cutoff := fmt.Sprintf("-%d days", max(int(interval/(24*time.Hour)), 1))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf(`store: unable to start transaction: %v`, err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id, feed_id, hash FROM entries WHERE status=$1 AND starred=0 AND share_code='' AND created_at < datetime('now', $2) ORDER BY created_at ASC LIMIT $3`, status, cutoff, limit)
	if err != nil {
		return 0, fmt.Errorf(`store: unable to select archivable %s entries: %v`, status, err)
	}
	type archivedRow struct {
		id, feedID int64
		hash       string
	}
	var batch []archivedRow
	for rows.Next() {
		var row archivedRow
		if err := rows.Scan(&row.id, &row.feedID, &row.hash); err != nil {
			rows.Close()
			return 0, fmt.Errorf(`store: unable to scan archivable entry: %v`, err)
		}
		batch = append(batch, row)
	}
	iterationErr := rows.Err()
	rows.Close()
	if iterationErr != nil {
		return 0, fmt.Errorf(`store: unable to iterate archivable entries: %v`, iterationErr)
	}

	var count int64
	for _, row := range batch {
		if row.hash != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO entry_tombstones (feed_id, hash) VALUES ($1, $2) ON CONFLICT (feed_id, hash) DO NOTHING`, row.feedID, row.hash); err != nil {
				return 0, fmt.Errorf(`store: unable to record tombstone: %v`, err)
			}
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE id=$1`, row.id)
		if err != nil {
			return 0, fmt.Errorf(`store: unable to archive entry #%d: %v`, row.id, err)
		}
		n, _ := result.RowsAffected()
		count += n
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf(`store: unable to commit archive of %s entries: %v`, status, err)
	}
	return count, nil
}

// FetchSchedulerJobsContext is the cancellation-aware scheduler counterpart of
// batchBuilder.FetchJobs. It deliberately contains the stable scheduler policy
// while refresh-claim ownership remains in the worker/runtime layer.
func (s *Storage) FetchSchedulerJobsContext(ctx context.Context, batchSize, errorLimit, limitPerHost int) (model.JobList, error) {
	query := `SELECT id, user_id, feed_url FROM feeds WHERE parsing_error_count < $1 AND disabled=0 AND next_check_at < CURRENT_TIMESTAMP AND (refresh_claim_token='' OR refresh_claim_expires_at IS NULL OR datetime(refresh_claim_expires_at) <= CURRENT_TIMESTAMP) ORDER BY next_check_at ASC, id ASC`
	args := []any{errorLimit}
	if errorLimit <= 0 {
		query = `SELECT id, user_id, feed_url FROM feeds WHERE disabled=0 AND next_check_at < CURRENT_TIMESTAMP AND (refresh_claim_token='' OR refresh_claim_expires_at IS NULL OR datetime(refresh_claim_expires_at) <= CURRENT_TIMESTAMP) ORDER BY next_check_at ASC, id ASC`
		args = nil
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch batch of jobs: %v`, err)
	}
	defer rows.Close()

	jobs := make(model.JobList, 0, batchSize)
	hosts := make(map[string]int)
	rowsSeen := 0
	maxRows := 0
	if batchSize > 0 && limitPerHost > 0 {
		maxRows = batchSize*100 + 1000
		if maxRows > 1_000_000 {
			maxRows = 1_000_000
		}
	}
	for rows.Next() {
		var job model.Job
		if err := rows.Scan(&job.FeedID, &job.UserID, &job.FeedURL); err != nil {
			return nil, fmt.Errorf(`store: unable to fetch job record: %v`, err)
		}
		job.Scheduled = true
		rowsSeen++
		if limitPerHost > 0 {
			host := urllib.Domain(job.FeedURL)
			if hosts[host] >= limitPerHost {
				if maxRows > 0 && rowsSeen >= maxRows {
					break
				}
				continue
			}
			hosts[host]++
		}
		jobs = append(jobs, job)
		if maxRows > 0 && rowsSeen >= maxRows {
			break
		}
		if batchSize > 0 && len(jobs) >= batchSize {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(`store: error iterating on job records: %v`, err)
	}
	return jobs, nil
}
