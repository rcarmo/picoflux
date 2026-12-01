// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage // import "miniflux.app/v2/internal/storage"

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrFeedRefreshClaimed indicates that another refresh owns the feed lease.
var ErrFeedRefreshClaimed = errors.New("store: feed refresh is already in progress")

// ErrFeedRefreshClaimLost indicates that a lease expired and was acquired by
// another worker. It fences stale workers from committing or releasing work.
var ErrFeedRefreshClaimLost = errors.New("store: feed refresh claim was lost")

const feedRefreshLeaseFallback = 5 * time.Minute

// ClaimFeedRefresh atomically acquires a recoverable lease for one feed.
func (s *Storage) ClaimFeedRefresh(userID, feedID int64, token string, lease time.Duration) (bool, error) {
	return s.ClaimFeedRefreshContext(context.Background(), userID, feedID, token, lease)
}

// ClaimFeedRefreshContext is ClaimFeedRefresh with cancellation support.
func (s *Storage) ClaimFeedRefreshContext(ctx context.Context, userID, feedID int64, token string, lease time.Duration) (bool, error) {
	return s.claimFeedRefreshContext(ctx, userID, feedID, token, lease, false)
}

// ClaimScheduledFeedRefreshContext atomically rechecks scheduler eligibility.
// A queued scheduler job that became disabled or was refreshed since selection
// is skipped, while explicit manual/forced callers use ClaimFeedRefreshContext.
func (s *Storage) ClaimScheduledFeedRefreshContext(ctx context.Context, userID, feedID int64, token string, lease time.Duration) (bool, error) {
	return s.claimFeedRefreshContext(ctx, userID, feedID, token, lease, true)
}

func (s *Storage) claimFeedRefreshContext(ctx context.Context, userID, feedID int64, token string, lease time.Duration, scheduled bool) (bool, error) {
	if token == "" {
		return false, errors.New("store: feed refresh claim token is empty")
	}
	if lease <= 0 {
		lease = feedRefreshLeaseFallback
	}

	deadline := time.Now().Add(lease)
	eligibility := ""
	if scheduled {
		eligibility = " AND disabled=0 AND next_check_at < CURRENT_TIMESTAMP"
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE feeds
		SET refresh_claim_token=$1, refresh_claim_expires_at=$2
		WHERE id=$3 AND user_id=$4 AND (
			refresh_claim_token='' OR
			refresh_claim_expires_at IS NULL OR
			datetime(refresh_claim_expires_at) <= CURRENT_TIMESTAMP
		)`+eligibility, token, deadline, feedID, userID)
	if err != nil {
		return false, fmt.Errorf("store: unable to claim feed refresh #%d: %w", feedID, err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: unable to inspect feed refresh claim #%d: %w", feedID, err)
	}
	return count == 1, nil
}

// ReleaseFeedRefresh clears only the lease identified by token. A stale owner
// can never release a successor's claim.
func (s *Storage) ReleaseFeedRefresh(userID, feedID int64, token string) error {
	return s.ReleaseFeedRefreshContext(context.Background(), userID, feedID, token)
}

// ReleaseFeedRefreshContext is the bounded release form used by cancelled workers.
func (s *Storage) ReleaseFeedRefreshContext(ctx context.Context, userID, feedID int64, token string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE feeds
		SET refresh_claim_token='', refresh_claim_expires_at=NULL
		WHERE id=$1 AND user_id=$2 AND refresh_claim_token=$3
	`, feedID, userID, token)
	if err != nil {
		return fmt.Errorf("store: unable to release feed refresh #%d: %w", feedID, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: unable to inspect feed refresh release #%d: %w", feedID, err)
	}
	if count != 1 {
		return ErrFeedRefreshClaimLost
	}
	return nil
}

// RenewFeedRefresh extends the lease only if the token still owns it. The
// database comparison fences an expired worker that lost the claim to a newer
// refresh.
func (s *Storage) RenewFeedRefresh(userID, feedID int64, token string, lease time.Duration) error {
	return s.RenewFeedRefreshContext(context.Background(), userID, feedID, token, lease)
}

// RenewFeedRefreshContext is the cancellation-aware heartbeat form.
func (s *Storage) RenewFeedRefreshContext(ctx context.Context, userID, feedID int64, token string, lease time.Duration) error {
	if lease <= 0 {
		lease = feedRefreshLeaseFallback
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE feeds
		SET refresh_claim_expires_at=$1
		WHERE id=$2 AND user_id=$3 AND refresh_claim_token=$4
	`, time.Now().Add(lease), feedID, userID, token)
	if err != nil {
		return fmt.Errorf("store: unable to renew feed refresh #%d: %w", feedID, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: unable to inspect feed refresh renewal #%d: %w", feedID, err)
	}
	if count != 1 {
		return ErrFeedRefreshClaimLost
	}
	return nil
}

func fenceFeedRefreshTransaction(tx *sql.Tx, userID, feedID int64, token string, lease time.Duration) error {
	if lease <= 0 {
		lease = feedRefreshLeaseFallback
	}
	result, err := tx.Exec(`
		UPDATE feeds
		SET refresh_claim_expires_at=$1
		WHERE id=$2 AND user_id=$3 AND refresh_claim_token=$4
	`, time.Now().Add(lease), feedID, userID, token)
	if err != nil {
		return fmt.Errorf("store: unable to fence feed refresh #%d: %w", feedID, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: unable to inspect feed refresh fence #%d: %w", feedID, err)
	}
	if count != 1 {
		return ErrFeedRefreshClaimLost
	}
	return nil
}
