// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	"miniflux.app/v2/internal/model"
)

func testEntry(hash string) *model.Entry {
	entry := model.NewEntry()
	entry.Hash = hash
	entry.Title = hash
	entry.URL = "https://example.org/entry/" + hash
	entry.Date = time.Now().UTC()
	return entry
}

func TestCreateFeedRollsBackEntriesAndFeed(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "atomic-create")
	category, err := store.FirstCategory(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		CREATE TRIGGER reject_later_entry BEFORE INSERT ON entries
		WHEN NEW.hash='reject'
		BEGIN SELECT RAISE(ABORT, 'synthetic entry failure'); END;
	`); err != nil {
		t.Fatal(err)
	}

	feed := &model.Feed{
		UserID: user.ID, Category: category, Title: "Atomic", FeedURL: "https://example.org/atomic.xml",
		Entries: model.Entries{testEntry("first"), testEntry("reject")},
	}
	if err := store.CreateFeed(feed); err == nil {
		t.Fatal("expected the synthetic second-entry failure")
	}

	var feedCount, entryCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM feeds WHERE feed_url=$1`, feed.FeedURL).Scan(&feedCount); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM entries WHERE hash IN ('first','reject')`).Scan(&entryCount); err != nil {
		t.Fatal(err)
	}
	if feedCount != 0 || entryCount != 0 {
		t.Fatalf("partial feed creation persisted: feeds=%d entries=%d", feedCount, entryCount)
	}
}

func TestRefreshFeedEntriesIsAtomic(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "atomic-refresh")
	feed := createTestFeed(t, store, user, "https://example.org/refresh.xml")
	if _, err := store.db.Exec(`
		CREATE TRIGGER reject_later_refresh BEFORE INSERT ON entries
		WHEN NEW.hash='reject-refresh'
		BEGIN SELECT RAISE(ABORT, 'synthetic refresh failure'); END;
	`); err != nil {
		t.Fatal(err)
	}

	entries := model.Entries{testEntry("would-commit-first"), testEntry("reject-refresh")}
	if _, err := store.RefreshFeedEntries(user.ID, feed.ID, entries, true); err == nil {
		t.Fatal("expected the synthetic refresh failure")
	}
	var count int
	if err := store.db.QueryRow(`SELECT count(*) FROM entries WHERE feed_id=$1`, feed.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("partial refresh persisted %d entries", count)
	}
}

func TestCommitFeedRefreshRollsBackEntriesWhenMetadataFails(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "atomic-refresh-commit")
	feed := createTestFeed(t, store, user, "https://example.org/atomic-commit.xml")
	if claimed, err := store.ClaimFeedRefresh(user.ID, feed.ID, "atomic", time.Minute); err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	if _, err := store.db.Exec(`
		CREATE TRIGGER reject_refresh_metadata BEFORE UPDATE OF etag_header ON feeds
		WHEN NEW.etag_header='reject-metadata'
		BEGIN SELECT RAISE(ABORT, 'synthetic metadata failure'); END;
	`); err != nil {
		t.Fatal(err)
	}

	feed.EtagHeader = "reject-metadata"
	feed.CheckedAt = time.Now().UTC()
	feed.NextCheckAt = time.Now().UTC().Add(time.Hour)
	entry := testEntry("rolled-back-new-entry")
	entry.Enclosures = model.EnclosureList{{
		URL:      "https://cdn.example.org/rolled-back.mp3",
		MimeType: "audio/mpeg",
	}}
	if _, err := store.CommitFeedRefreshWithClaimContext(
		context.Background(),
		feed,
		user.ID,
		feed.ID,
		model.Entries{entry},
		true,
		"atomic",
		time.Minute,
	); err == nil {
		t.Fatal("expected metadata failure")
	}

	var entryCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM entries WHERE feed_id=$1`, feed.ID).Scan(&entryCount); err != nil {
		t.Fatal(err)
	}
	if entryCount != 0 {
		t.Fatalf("metadata failure left %d entries committed", entryCount)
	}
	var enclosureCount, ftsCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM enclosures`).Scan(&enclosureCount); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM entries_fts`).Scan(&ftsCount); err != nil {
		t.Fatal(err)
	}
	if enclosureCount != 0 || ftsCount != 0 {
		t.Fatalf("metadata failure persisted derived rows: enclosures=%d fts=%d", enclosureCount, ftsCount)
	}
	var etag string
	if err := store.db.QueryRow(`SELECT etag_header FROM feeds WHERE id=$1`, feed.ID).Scan(&etag); err != nil {
		t.Fatal(err)
	}
	if etag != "" {
		t.Fatalf("metadata failure persisted etag %q", etag)
	}
}

func TestCommitFeedRefreshPreservesConcurrentSettings(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "preserve-settings")
	created := createTestFeed(t, store, user, "https://example.org/preserve-settings.xml")
	stale, err := store.FeedByID(user.ID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimFeedRefresh(user.ID, created.ID, "preserve", time.Minute); err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}

	if _, err := store.db.Exec(`
		UPDATE feeds
		SET title='Concurrent title', crawler=1, cookie='concurrent-cookie', scraper_rules='article'
		WHERE id=$1
	`, created.ID); err != nil {
		t.Fatal(err)
	}

	checkedAt := time.Now().UTC().Add(-time.Minute)
	nextCheck := time.Now().UTC().Add(time.Hour)
	stale.EtagHeader = "fresh-etag"
	stale.LastModifiedHeader = "fresh-modified"
	stale.CheckedAt = checkedAt
	stale.NextCheckAt = nextCheck
	stale.ParsingErrorMsg = ""
	stale.ParsingErrorCount = 0
	stale.Language = "fr"
	if _, err := store.CommitFeedRefreshWithClaimContext(
		context.Background(), stale, user.ID, created.ID, nil, false, "preserve", time.Minute,
	); err != nil {
		t.Fatal(err)
	}

	got, err := store.FeedByID(user.ID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Concurrent title" || !got.Crawler || got.Cookie != "concurrent-cookie" || got.ScraperRules != "article" {
		t.Fatalf("refresh clobbered concurrent settings: %+v", got)
	}
	if got.EtagHeader != "fresh-etag" || got.LastModifiedHeader != "fresh-modified" || got.Language != "fr" {
		t.Fatalf("refresh metadata not committed: %+v", got)
	}
	if got.CheckedAt.Unix() != checkedAt.Unix() || got.NextCheckAt.Unix() != nextCheck.Unix() {
		t.Fatalf("refresh times not committed: checked=%v next=%v", got.CheckedAt, got.NextCheckAt)
	}
}

func TestUpdateFeedErrorRejectsMissingRows(t *testing.T) {
	store := newTestStore(t)
	missing := &model.Feed{ID: 999999, UserID: 999999, FeedURL: "https://example.org/missing.xml"}
	if err := store.UpdateFeedError(missing); err == nil {
		t.Fatal("missing feed error update was reported as success")
	}
}

func TestScheduledRefreshClaimRechecksQueueEligibility(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "scheduled-claim")
	feed := createTestFeed(t, store, user, "https://example.org/scheduled-claim.xml")
	if _, err := store.db.Exec(`UPDATE feeds SET next_check_at=datetime('now','-1 minute'), disabled=0 WHERE id=$1`, feed.ID); err != nil {
		t.Fatal(err)
	}

	jobs, err := store.FetchSchedulerJobsContext(context.Background(), 10, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || !jobs[0].Scheduled {
		t.Fatalf("scheduler origin was not retained: %+v", jobs)
	}

	// Simulate a manual refresh committing between scheduler selection and
	// worker claim. The now-stale scheduled job must not claim the feed.
	if _, err := store.db.Exec(`UPDATE feeds SET next_check_at=datetime('now','+1 hour') WHERE id=$1`, feed.ID); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimScheduledFeedRefreshContext(context.Background(), user.ID, feed.ID, "stale-scheduled", time.Minute); err != nil || claimed {
		t.Fatalf("stale scheduled claim: claimed=%v err=%v", claimed, err)
	}

	// Explicit manual refreshes remain eligible even when a feed is not due.
	if claimed, err := store.ClaimFeedRefreshContext(context.Background(), user.ID, feed.ID, "manual", time.Minute); err != nil || !claimed {
		t.Fatalf("manual claim: claimed=%v err=%v", claimed, err)
	}
	if err := store.ReleaseFeedRefreshContext(context.Background(), user.ID, feed.ID, "manual"); err != nil {
		t.Fatal(err)
	}

	if _, err := store.db.Exec(`UPDATE feeds SET disabled=1, next_check_at=datetime('now','-1 minute') WHERE id=$1`, feed.ID); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimScheduledFeedRefreshContext(context.Background(), user.ID, feed.ID, "disabled-scheduled", time.Minute); err != nil || claimed {
		t.Fatalf("disabled scheduled claim: claimed=%v err=%v", claimed, err)
	}
	if claimed, err := store.ClaimFeedRefreshContext(context.Background(), user.ID, feed.ID, "disabled-manual", time.Minute); err != nil || !claimed {
		t.Fatalf("manual claim of disabled feed: claimed=%v err=%v", claimed, err)
	}
}

func TestReederCacheInvalidationFollowsSuccessfulRefreshClaims(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "claim-cache")
	feed := createTestFeed(t, store, user, "https://example.org/claim-cache.xml")
	if claimed, err := store.ClaimFeedRefresh(user.ID, feed.ID, "fresh", time.Minute); err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	if _, err := store.ReederSources(user.ID); err != nil {
		t.Fatal(err)
	}
	before := store.ReederListVersion()
	if _, err := store.CommitFeedRefreshWithClaimContext(context.Background(), feed, user.ID, feed.ID, model.Entries{testEntry("cache-fresh")}, false, "stale", time.Minute); !errors.Is(err, ErrFeedRefreshClaimLost) {
		t.Fatalf("stale commit: got %v", err)
	}
	if after := store.ReederListVersion(); after != before {
		t.Fatalf("rejected claim advanced Reeder version: %d -> %d", before, after)
	}
	store.reederSourcesMu.Lock()
	_, stillCached := store.reederSourcesCache[user.ID]
	store.reederSourcesMu.Unlock()
	if !stillCached {
		t.Fatal("rejected claim invalidated the cached sources")
	}

	if _, err := store.CommitFeedRefreshWithClaimContext(context.Background(), feed, user.ID, feed.ID, model.Entries{testEntry("cache-fresh")}, false, "fresh", time.Minute); err != nil {
		t.Fatal(err)
	}
	if after := store.ReederListVersion(); after <= before {
		t.Fatalf("successful claim did not advance Reeder version: %d -> %d", before, after)
	}
	store.reederSourcesMu.Lock()
	_, cached := store.reederSourcesCache[user.ID]
	store.reederSourcesMu.Unlock()
	if cached {
		t.Fatal("successful claim retained stale Reeder sources")
	}
}

func TestFeedRefreshClaimsFenceStaleOwners(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "claims")
	feed := createTestFeed(t, store, user, "https://example.org/claims.xml")

	claimed, err := store.ClaimFeedRefresh(user.ID, feed.ID, "first", time.Minute)
	if err != nil || !claimed {
		t.Fatalf("first claim: claimed=%v err=%v", claimed, err)
	}
	claimed, err = store.ClaimFeedRefresh(user.ID, feed.ID, "second", time.Minute)
	if err != nil || claimed {
		t.Fatalf("overlapping claim: claimed=%v err=%v", claimed, err)
	}

	if _, err := store.db.Exec(`UPDATE feeds SET refresh_claim_expires_at=datetime('now','-1 second') WHERE id=$1`, feed.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err = store.ClaimFeedRefresh(user.ID, feed.ID, "second", time.Minute)
	if err != nil || !claimed {
		t.Fatalf("expired claim recovery: claimed=%v err=%v", claimed, err)
	}
	if err := store.ReleaseFeedRefresh(user.ID, feed.ID, "first"); !errors.Is(err, ErrFeedRefreshClaimLost) {
		t.Fatalf("stale release: got %v", err)
	}
	claimed, err = store.ClaimFeedRefresh(user.ID, feed.ID, "third", time.Minute)
	if err != nil || claimed {
		t.Fatalf("stale release cleared successor: claimed=%v err=%v", claimed, err)
	}
}

func TestFeedRefreshClaimFencesStaleWrites(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "claim-fence")
	feed := createTestFeed(t, store, user, "https://example.org/fenced.xml")
	if claimed, err := store.ClaimFeedRefresh(user.ID, feed.ID, "old", time.Minute); err != nil || !claimed {
		t.Fatalf("old claim: %v, %v", claimed, err)
	}
	if _, err := store.db.Exec(`UPDATE feeds SET refresh_claim_expires_at=datetime('now','-1 second') WHERE id=$1`, feed.ID); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimFeedRefresh(user.ID, feed.ID, "new", time.Minute); err != nil || !claimed {
		t.Fatalf("new claim: %v, %v", claimed, err)
	}

	feed.ParsingErrorCount = 7
	feed.ParsingErrorMsg = "stale"
	if err := store.UpdateFeedErrorWithClaim(feed, "old", time.Minute); !errors.Is(err, ErrFeedRefreshClaimLost) {
		t.Fatalf("stale error write: got %v", err)
	}
	var persistedCount int
	if err := store.db.QueryRow(`SELECT parsing_error_count FROM feeds WHERE id=$1`, feed.ID).Scan(&persistedCount); err != nil {
		t.Fatal(err)
	}
	if persistedCount != 0 {
		t.Fatalf("stale owner changed feed: parsing_error_count=%d", persistedCount)
	}
}

func TestBatchBuilderFillsAfterPerHostCap(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "batch-fill")
	category, err := store.FirstCategory(user.ID)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 40; i++ {
		host := "hot.example.org"
		if i >= 20 {
			host = fmt.Sprintf("other-%d.example.org", i-20)
		}
		feedURL := "https://" + host + "/feed/" + url.PathEscape(string(rune('a'+i)))
		feed := &model.Feed{UserID: user.ID, Category: category, FeedURL: feedURL, SiteURL: "https://" + host, Title: feedURL}
		if err := store.CreateFeed(feed); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db.Exec(`UPDATE feeds SET next_check_at=datetime('now','-1 day') WHERE user_id=$1`, user.ID); err != nil {
		t.Fatal(err)
	}

	jobs, err := store.NewBatchBuilder().WithUserID(user.ID).WithBatchSize(10).WithNextCheckExpired().WithLimitPerHost(2).FetchJobs()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 10 {
		t.Fatalf("got %d jobs, want 10", len(jobs))
	}
	hot := 0
	for _, job := range jobs {
		if parsed, err := url.Parse(job.FeedURL); err == nil && parsed.Hostname() == "hot.example.org" {
			hot++
		}
	}
	if hot != 2 {
		t.Fatalf("got %d hot-host jobs, want 2", hot)
	}
}
