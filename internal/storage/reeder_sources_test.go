// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"sync"
	"testing"
	"time"

	"miniflux.app/v2/internal/model"
)

func TestReederSourcesCountsAndHierarchy(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "alice")
	other := createTestUser(t, store, "bob")
	news, err := store.CreateCategory(user.ID, &model.CategoryCreationRequest{Title: "News"})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	empty, err := store.CreateCategory(user.ID, &model.CategoryCreationRequest{Title: "Empty"})
	if err != nil {
		t.Fatalf("create empty category: %v", err)
	}
	defaultCategory, err := store.FirstCategory(user.ID)
	if err != nil {
		t.Fatalf("first category: %v", err)
	}

	feedA := createFeedInCategory(t, store, user, news, "A", "https://example.com/a.xml")
	feedB := createFeedInCategory(t, store, user, news, "B", "https://example.com/b.xml")
	feedC := createFeedInCategory(t, store, user, defaultCategory, "C", "https://example.com/c.xml")
	otherFeed := createTestFeed(t, store, other, "https://example.com/other.xml")
	_ = empty

	feedA.ParsingErrorCount = 2
	if err := store.UpdateFeed(feedA); err != nil {
		t.Fatalf("set parsing error: %v", err)
	}

	now := time.Now()
	aUnread := insertEntry(t, store, user, feedA, "a-unread", "A unread", "body", now)
	aRead := insertEntry(t, store, user, feedA, "a-read", "A read", "body", now.Add(-time.Minute))
	insertEntry(t, store, user, feedB, "b-unread", "B unread", "body", now.Add(-2*time.Minute))
	insertEntry(t, store, user, feedC, "c-read", "C read", "body", now.Add(-3*time.Minute))
	insertEntry(t, store, other, otherFeed, "other", "Other user", "body", now)

	if err := store.SetEntriesStatus(user.ID, []int64{aRead.ID, cEntryID(t, store, user, feedC)}, model.EntryStatusRead); err != nil {
		t.Fatalf("set read status: %v", err)
	}
	if err := store.SetEntriesStarredState(user.ID, []int64{aUnread.ID, aRead.ID}, true); err != nil {
		t.Fatalf("set starred: %v", err)
	}

	sources, err := store.ReederSources(user.ID)
	if err != nil {
		t.Fatalf("ReederSources: %v", err)
	}
	if sources.Unread != 2 || sources.Starred != 2 || sources.History != 2 || sources.Total != 4 {
		t.Errorf("global counts = unread %d, starred %d, history %d, total %d; want 2, 2, 2, 4", sources.Unread, sources.Starred, sources.History, sources.Total)
	}
	for filter, want := range map[string]int{"unread": 2, "starred": 2, "history": 2, "all": 4} {
		if got := sources.Count(filter); got != want {
			t.Errorf("global Count(%q) = %d, want %d", filter, got, want)
		}
	}
	if len(sources.Categories) != 3 {
		t.Fatalf("categories = %d, want 3 including empty", len(sources.Categories))
	}
	newsSource := categoryByTitle(t, sources, "News")
	if newsSource.Unread != 2 || newsSource.Starred != 2 || newsSource.History != 1 || newsSource.Total != 3 || len(newsSource.Feeds) != 2 {
		t.Errorf("News source = %+v, want counts unread/starred/history/total 2/2/1/3 and two feeds", newsSource)
	}
	for filter, want := range map[string]int{"unread": 2, "starred": 2, "history": 1, "all": 3} {
		if got := newsSource.Count(filter); got != want {
			t.Errorf("News Count(%q) = %d, want %d", filter, got, want)
		}
	}
	emptySource := categoryByTitle(t, sources, "Empty")
	if emptySource.Total != 0 || len(emptySource.Feeds) != 0 {
		t.Errorf("empty category = %+v", emptySource)
	}
	feedSource := feedByID(t, sources, feedA.ID)
	if feedSource.Unread != 1 || feedSource.Starred != 2 || feedSource.History != 1 || feedSource.Total != 2 || !feedSource.ParsingError {
		t.Errorf("feed A source = %+v", feedSource)
	}

	hiddenCategory, err := store.CreateCategory(user.ID, &model.CategoryCreationRequest{Title: "Hidden Folder", HideGlobally: true})
	if err != nil {
		t.Fatalf("create hidden category: %v", err)
	}
	hiddenFeed := createFeedInCategory(t, store, user, hiddenCategory, "Hidden feed", "https://example.com/hidden.xml")
	hiddenUnread := insertEntry(t, store, user, hiddenFeed, "hidden-unread", "Hidden", "body", now)
	if err := store.SetEntriesStarredState(user.ID, []int64{hiddenUnread.ID}, true); err != nil {
		t.Fatalf("star hidden entry: %v", err)
	}

	sources, err = store.ReederSources(user.ID)
	if err != nil {
		t.Fatalf("ReederSources with hidden feed: %v", err)
	}
	if sources.Unread != 2 {
		t.Errorf("global unread = %d, want 2 excluding hidden category", sources.Unread)
	}
	if sources.Starred != 3 || sources.History != 2 || sources.Total != 5 {
		t.Errorf("global all/starred/history = %d/%d/%d, want 5/3/2", sources.Total, sources.Starred, sources.History)
	}
	if got := categoryByTitle(t, sources, "Hidden Folder"); got.Unread != 1 || got.History != 0 {
		t.Errorf("hidden folder unread/history = %d/%d, want 1/0 for per-folder counts", got.Unread, got.History)
	}

	allUnread := insertEntry(t, store, user, hiddenFeed, "hidden-unread-2", "Hidden unread 2", "body", now)
	if err := store.SetEntriesStatus(user.ID, []int64{aRead.ID, cEntryID(t, store, user, feedC)}, model.EntryStatusUnread); err != nil {
		t.Fatalf("restore visible reads as unread: %v", err)
	}
	if allUnread.ID == 0 {
		t.Fatal("hidden unread fixture missing")
	}
	sources, err = store.ReederSources(user.ID)
	if err != nil {
		t.Fatalf("ReederSources all-unread: %v", err)
	}
	if sources.Unread != 4 || sources.History != 0 || sources.Count("history") != 0 {
		t.Errorf("all-unread global counts = unread %d history %d Count(history) %d, want 4,0,0", sources.Unread, sources.History, sources.Count("history"))
	}
}

func TestReederListValidatorHasBootNamespace(t *testing.T) {
	first := NewStorage(nil)
	second := NewStorage(nil)
	if first.ReederListValidator(0, 7, "en_US", "all", "all") == second.ReederListValidator(0, 7, "en_US", "all", "all") {
		t.Fatal("separate Storage instances reused a validator")
	}
}

func TestReederSourcesCachePublicationIsBounded(t *testing.T) {
	store := NewStorage(nil)
	store.reederSourcesMu.Lock()
	epoch := store.reederSourcesEpoch
	store.reederSourcesMu.Unlock()
	var wg sync.WaitGroup
	for id := int64(1); id <= 80; id++ {
		wg.Add(1)
		go func(userID int64) {
			defer wg.Done()
			store.publishReederSources(userID, &model.ReederSources{ScopeID: userID}, epoch, 0, time.Now().Add(time.Minute))
		}(id)
	}
	wg.Wait()
	store.reederSourcesMu.Lock()
	defer store.reederSourcesMu.Unlock()
	if len(store.reederSourcesCache) != reederSourcesCacheLimit {
		t.Fatalf("cache entries = %d, want %d", len(store.reederSourcesCache), reederSourcesCacheLimit)
	}
}

func TestReederSourcesStalePublicationIsRejected(t *testing.T) {
	store := NewStorage(nil)
	store.reederSourcesMu.Lock()
	epoch, generation := store.reederSourcesEpoch, store.reederSourcesVersions[7]
	store.reederSourcesMu.Unlock()
	store.InvalidateReederSources(0)
	if store.publishReederSources(7, &model.ReederSources{ScopeID: 7}, epoch, generation, time.Now().Add(time.Minute)) {
		t.Fatal("pre-invalidation miss published after global invalidation")
	}
	store.reederSourcesMu.Lock()
	epoch, generation = store.reederSourcesEpoch, store.reederSourcesVersions[7]
	store.reederSourcesMu.Unlock()
	store.InvalidateReederSources(7)
	if store.publishReederSources(7, &model.ReederSources{ScopeID: 7}, epoch, generation, time.Now().Add(time.Minute)) {
		t.Fatal("pre-invalidation miss published after per-user invalidation")
	}
}

func TestRemoveUserInvalidatesReederSources(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "removed-sources")
	store.reederSourcesMu.Lock()
	store.reederSourcesCache[user.ID] = reederSourcesCacheEntry{expires: time.Now().Add(time.Minute), data: &model.ReederSources{ScopeID: user.ID}}
	store.reederSourcesMu.Unlock()
	if err := store.RemoveUser(user.ID); err != nil {
		t.Fatalf("remove user: %v", err)
	}
	store.reederSourcesMu.Lock()
	_, cached := store.reederSourcesCache[user.ID]
	store.reederSourcesMu.Unlock()
	if cached {
		t.Fatal("removed user retained Reeder source cache entry")
	}
}

func createFeedInCategory(t *testing.T, store *Storage, user *model.User, category *model.Category, title, feedURL string) *model.Feed {
	t.Helper()
	feed := &model.Feed{UserID: user.ID, Category: category, Title: title, FeedURL: feedURL, SiteURL: "https://example.com"}
	if err := store.CreateFeed(feed); err != nil {
		t.Fatalf("create feed %q: %v", title, err)
	}
	return feed
}

func cEntryID(t *testing.T, store *Storage, user *model.User, feed *model.Feed) int64 {
	t.Helper()
	entries, err := store.NewEntryQueryBuilder(user.ID).WithFeedID(feed.ID).GetEntries()
	if err != nil || len(entries) != 1 {
		t.Fatalf("fetch C entry: len=%d err=%v", len(entries), err)
	}
	return entries[0].ID
}

func categoryByTitle(t *testing.T, sources *model.ReederSources, title string) model.ReederCategory {
	t.Helper()
	for _, category := range sources.Categories {
		if category.Title == title {
			return category
		}
	}
	t.Fatalf("category %q not found", title)
	return model.ReederCategory{}
}

func feedByID(t *testing.T, sources *model.ReederSources, id int64) model.ReederFeed {
	t.Helper()
	for _, feed := range sources.Feeds {
		if feed.ID == id {
			return feed
		}
	}
	t.Fatalf("feed %d not found", id)
	return model.ReederFeed{}
}
