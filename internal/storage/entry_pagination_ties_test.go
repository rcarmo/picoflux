// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"testing"
	"time"
)

func TestEntryPaginationPreservesLegacyTieOrder(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "pagination-legacy-ties")
	feed := createTestFeed(t, store, user, "https://example.org/pagination-legacy-ties.xml")
	published := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)

	entries := make([]int64, 3)
	for i := range entries {
		entries[i] = insertEntry(t, store, user, feed, "legacy-tie-"+string(rune('a'+i)), "Tie", "body", published).ID
	}
	prev, next, err := store.NewEntryPaginationBuilder(user.ID, entries[1], "published_at", "desc").
		WithFeedID(feed.ID).
		Entries()
	if err != nil {
		t.Fatalf("pagination: %v", err)
	}
	if prev == nil || prev.ID != entries[0] {
		t.Errorf("prev = %+v, want legacy lower ID %d", prev, entries[0])
	}
	if next == nil || next.ID != entries[2] {
		t.Errorf("next = %+v, want legacy higher ID %d", next, entries[2])
	}
}

func TestEntryPaginationMatchesListOrderForTiedDates(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "pagination-ties")
	feed := createTestFeed(t, store, user, "https://example.org/pagination-ties.xml")
	published := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)

	entries := make([]int64, 3)
	for i := range entries {
		entry := insertEntry(t, store, user, feed, "tie-"+string(rune('a'+i)), "Tie", "body", published)
		entries[i] = entry.ID
	}
	if err := store.SetEntriesStarredState(user.ID, entries, true); err != nil {
		t.Fatalf("star entries: %v", err)
	}

	for _, test := range []struct {
		name      string
		direction string
		wantPrev  int64
		wantNext  int64
	}{
		{"ascending", "asc", entries[0], entries[2]},
		{"descending", "desc", entries[2], entries[0]},
	} {
		t.Run(test.name, func(t *testing.T) {
			list, err := store.NewEntryQueryBuilder(user.ID).
				WithFeedID(feed.ID).
				WithStarred(true).
				WithSorting("published_at", test.direction).
				WithSorting("id", test.direction).
				GetEntryIDs()
			if err != nil {
				t.Fatalf("list IDs: %v", err)
			}
			position, total, err := store.NewEntryQueryBuilder(user.ID).
				WithFeedID(feed.ID).
				WithStarred(true).
				WithSorting("published_at", test.direction).
				WithSorting("id", test.direction).
				EntryPositionAndCount(entries[1])
			if err != nil || position != 2 || total != 3 {
				t.Errorf("position/count = %d/%d err=%v, want 2/3", position, total, err)
			}
			if len(list) != 3 || list[1] != entries[1] {
				t.Fatalf("list order = %v, expected middle entry %d", list, entries[1])
			}

			prev, next, err := store.NewEntryPaginationBuilder(user.ID, entries[1], "published_at", test.direction).
				WithStrictListOrder().
				WithFeedID(feed.ID).
				WithStarred().
				Entries()
			if err != nil {
				t.Fatalf("pagination: %v", err)
			}
			if prev == nil || prev.ID != test.wantPrev {
				t.Errorf("prev = %+v, want ID %d", prev, test.wantPrev)
			}
			if next == nil || next.ID != test.wantNext {
				t.Errorf("next = %+v, want ID %d", next, test.wantNext)
			}
		})
	}
}
