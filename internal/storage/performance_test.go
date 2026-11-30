// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"miniflux.app/v2/internal/model"
)

func benchmarkEntryStore(b *testing.B) (*Storage, *model.User, []int64) {
	b.Helper()
	store := newTestStore(b)
	user := createTestUser(b, store, "reader")
	feed := createTestFeed(b, store, user, "https://example.org/news.xml")
	published := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	body := strings.Repeat("Today's local news update covers the community, forecasts and archive notes. ", 24)
	ids := make([]int64, 0, 512)
	for i := range cap(ids) {
		content := body
		if i%5 == 0 {
			content += "A separate technology feature documents satellite observations."
		}
		entry := insertEntry(b, store, user, feed, fmt.Sprintf("entry-%d", i), fmt.Sprintf("Daily update %d", i), content, published.Add(time.Duration(i)*time.Minute))
		ids = append(ids, entry.ID)
	}
	return store, user, ids
}

func BenchmarkSQLitePageMark(b *testing.B) {
	store, user, ids := benchmarkEntryStore(b)
	page := ids[len(ids)-128:]
	totalChanges := func() int64 {
		b.Helper()
		var changes int64
		if err := store.db.QueryRow(`SELECT total_changes()`).Scan(&changes); err != nil {
			b.Fatal(err)
		}
		return changes
	}
	before := totalChanges()
	status := model.EntryStatusRead
	b.ReportAllocs()
	for b.Loop() {
		if count, err := store.SetEntriesStatusAndCountVisible(user.ID, page, status); err != nil || count != len(page) {
			b.Fatalf("mark page: visible=%d, err=%v", count, err)
		}
		if status == model.EntryStatusRead {
			status = model.EntryStatusUnread
		} else {
			status = model.EntryStatusRead
		}
	}
	b.ReportMetric(float64(totalChanges()-before)/float64(b.N), "sqlite-changes/op")
}

// Search is a read-side control. Each result includes the entry's stored body.
func BenchmarkSQLiteSearch(b *testing.B) {
	store, user, _ := benchmarkEntryStore(b)
	b.ReportAllocs()
	for b.Loop() {
		entries, err := store.NewEntryQueryBuilder(user.ID).WithSearchQuery("satellite").WithLimit(40).GetEntries()
		if err != nil || len(entries) != 40 {
			b.Fatalf("search: entries=%d, err=%v", len(entries), err)
		}
	}
}
