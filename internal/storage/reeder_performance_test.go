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

const (
	reederBenchmarkFeeds   = 150
	reederBenchmarkEntries = 3000
	reederBenchmarkPage    = 150
)

func benchmarkReederStore(b *testing.B) (*Storage, *model.User) {
	b.Helper()
	store := newTestStore(b)
	user := createTestUser(b, store, "reeder-perf")
	published := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	body := strings.Repeat("A deterministic Reeder list preview with meaningful editorial content. ", 40)
	for feedIndex := range reederBenchmarkFeeds {
		feed := createTestFeed(b, store, user, fmt.Sprintf("https://example.test/feed-%03d.xml", feedIndex))
		for entryIndex := range reederBenchmarkEntries / reederBenchmarkFeeds {
			index := feedIndex*(reederBenchmarkEntries/reederBenchmarkFeeds) + entryIndex
			insertEntry(b, store, user, feed, fmt.Sprintf("reeder-%04d", index), fmt.Sprintf("Reeder benchmark story %04d", index), body, published.Add(-time.Duration(index)*time.Minute))
		}
	}
	b.ResetTimer()
	return store, user
}

func BenchmarkReederPrefixAll(b *testing.B) {
	store, user := benchmarkReederStore(b)
	b.ReportAllocs()
	for b.Loop() {
		entries, err := store.NewEntryQueryBuilder(user.ID).
			WithGloballyVisible().
			WithSorting(user.EntryOrder, user.EntryDirection).
			WithSorting("id", user.EntryDirection).
			WithLimit(reederBenchmarkPage).
			WithContentPrefix(4096).
			WithEnclosures().
			GetEntries()
		if err != nil || len(entries) != reederBenchmarkPage {
			b.Fatalf("all prefix: entries=%d err=%v", len(entries), err)
		}
	}
}

func BenchmarkReederPrefixUnread(b *testing.B) {
	store, user := benchmarkReederStore(b)
	entries := store.NewEntryQueryBuilder(user.ID)
	ids, err := entries.WithGloballyVisible().WithLimit(reederBenchmarkEntries).GetEntryIDs()
	if err != nil {
		b.Fatal(err)
	}
	readIDs := make([]int64, 0, len(ids)/2)
	for i := 1; i < len(ids); i += 2 {
		readIDs = append(readIDs, ids[i])
	}
	if err := store.SetEntriesStatus(user.ID, readIDs, model.EntryStatusRead); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		entries, err := store.NewEntryQueryBuilder(user.ID).
			WithGloballyVisible().
			WithStatuses(model.EntryStatusUnread).
			WithSorting(user.EntryOrder, user.EntryDirection).
			WithSorting("id", user.EntryDirection).
			WithLimit(reederBenchmarkPage).
			WithContentPrefix(4096).
			WithEnclosures().
			GetEntries()
		if err != nil || len(entries) != reederBenchmarkPage {
			b.Fatalf("unread prefix: entries=%d err=%v", len(entries), err)
		}
	}
}

func BenchmarkReederSourcesWarm(b *testing.B) {
	store, user := benchmarkReederStore(b)
	if _, err := store.ReederSources(user.ID); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		sources, err := store.ReederSources(user.ID)
		if err != nil || len(sources.Feeds) != reederBenchmarkFeeds {
			b.Fatalf("warm sources: feeds=%d err=%v", len(sources.Feeds), err)
		}
	}
}
