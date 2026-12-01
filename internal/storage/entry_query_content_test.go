// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"miniflux.app/v2/internal/database"
	"miniflux.app/v2/internal/model"
)

func BenchmarkEntryQueryContentSelection(b *testing.B) {
	db, err := database.NewConnectionPool(filepath.Join(b.TempDir(), "content-bench.db"), 1, 1, time.Minute)
	if err != nil {
		b.Fatalf("open database: %v", err)
	}
	b.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		b.Fatalf("migrate database: %v", err)
	}
	store := NewStorage(db)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "benchmark", Password: "password"})
	if err != nil {
		b.Fatalf("create user: %v", err)
	}
	category, err := store.FirstCategory(user.ID)
	if err != nil {
		b.Fatalf("first category: %v", err)
	}
	feed := &model.Feed{UserID: user.ID, Category: category, Title: "Benchmark", FeedURL: "https://example.org/benchmark", SiteURL: "https://example.org"}
	if err := store.CreateFeed(feed); err != nil {
		b.Fatalf("create feed: %v", err)
	}
	content := strings.Repeat("content ", 8192)
	for i := 0; i < 25; i++ {
		entry := model.NewEntry()
		entry.Hash = "benchmark-" + strconv.Itoa(i)
		entry.Title = "Benchmark entry"
		entry.URL = "https://example.org/benchmark/" + strconv.Itoa(i)
		entry.Content = content
		entry.Date = time.Now().Add(time.Duration(i) * time.Second)
		if _, err := store.InsertEntryForFeed(user.ID, feed.ID, entry); err != nil {
			b.Fatalf("insert entry: %v", err)
		}
	}

	for _, benchmark := range []struct {
		name  string
		build func(*EntryQueryBuilder) *EntryQueryBuilder
	}{
		{"without_content", func(builder *EntryQueryBuilder) *EntryQueryBuilder { return builder.WithoutContent() }},
		{"content_prefix_4096", func(builder *EntryQueryBuilder) *EntryQueryBuilder { return builder.WithContentPrefix(4096) }},
	} {
		b.Run(benchmark.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				entries, err := benchmark.build(store.NewEntryQueryBuilder(user.ID).WithLimit(25)).GetEntries()
				if err != nil {
					b.Fatal(err)
				}
				if len(entries) != 25 {
					b.Fatalf("entries = %d, want 25", len(entries))
				}
			}
		})
	}
}

func TestEntryQueryBuilderContentSelection(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "alice")
	feed := createTestFeed(t, store, user, "https://example.org/content.xml")
	const content = "αβγ🙂 café 🚀 <p>the rest</p>"
	entry := insertEntry(t, store, user, feed, "content-prefix", "Content prefix", content, time.Now())

	prefixed, err := store.NewEntryQueryBuilder(user.ID).
		WithEntryIDs(entry.ID).
		WithContentPrefix(7).
		GetEntry()
	if err != nil {
		t.Fatalf("WithContentPrefix query: %v", err)
	}
	if got, want := []rune(prefixed.Content), []rune(content)[:7]; string(got) != string(want) {
		t.Errorf("prefixed content = %q, want first 7 characters %q", prefixed.Content, string(want))
	}
	if !utf8.ValidString(prefixed.Content) {
		t.Errorf("prefix is not valid UTF-8: %q", prefixed.Content)
	}

	excluded, err := store.NewEntryQueryBuilder(user.ID).
		WithEntryIDs(entry.ID).
		WithContentPrefix(7).
		WithoutContent().
		GetEntry()
	if err != nil {
		t.Fatalf("WithoutContent query: %v", err)
	}
	if excluded.Content != "" {
		t.Errorf("WithoutContent after WithContentPrefix returned %q", excluded.Content)
	}

	full, err := store.NewEntryQueryBuilder(user.ID).
		WithEntryIDs(entry.ID).
		WithoutContent().
		WithContentPrefix(4096).
		GetEntry()
	if err != nil {
		t.Fatalf("WithContentPrefix after WithoutContent query: %v", err)
	}
	if full.Content != content {
		t.Errorf("WithContentPrefix after WithoutContent = %q, want full content %q", full.Content, content)
	}

	zero, err := store.NewEntryQueryBuilder(user.ID).
		WithEntryIDs(entry.ID).
		WithContentPrefix(0).
		GetEntry()
	if err != nil {
		t.Fatalf("WithContentPrefix(0): %v", err)
	}
	if zero.Content != content {
		t.Errorf("WithContentPrefix(0) = %q, want untruncated content", zero.Content)
	}
}
