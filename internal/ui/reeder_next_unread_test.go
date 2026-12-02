// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"miniflux.app/v2/internal/model"
)

func TestReederNextUnread(t *testing.T) {
	f := newReederRouteFixture(t)
	f.h.basePath = "/reader"
	f.user.EntryOrder = "published_at"
	f.user.EntryDirection = "asc"
	if err := f.store.UpdateUser(f.user); err != nil {
		t.Fatal(err)
	}
	insert := func(title string, hidden bool) (*model.Feed, int64) {
		t.Helper()
		feed := &model.Feed{UserID: f.user.ID, Category: f.feed.Category,
			Title: title, FeedURL: "https://example.org/" + title, HideGlobally: hidden}
		if err := f.store.CreateFeed(feed); err != nil {
			t.Fatal(err)
		}
		entry := model.NewEntry()
		entry.Hash = title
		entry.Title = title
		entry.URL = feed.FeedURL
		entry.Date = f.entries[0].Date
		if _, err := f.store.InsertEntryForFeed(f.user.ID, feed.ID, entry); err != nil {
			t.Fatal(err)
		}
		return feed, entry.ID
	}
	visibleFeed, otherID := insert("visible", false)
	hiddenFeed, hiddenID := insert("hidden", true)
	a, b, c := f.entries[0].ID, f.entries[1].ID, f.entries[2].ID
	update := func(status string, ids ...int64) {
		t.Helper()
		if err := f.store.SetEntriesStatus(f.user.ID, ids, status); err != nil {
			t.Fatal(err)
		}
	}
	check := func(scope string, anchor int64, want string) {
		t.Helper()
		r := f.request(t, http.MethodGet, fmt.Sprintf("/reeder/next-unread?scope=%s&entry_id=%d", scope, anchor), nil)
		f.h.showReederNextUnread(r.recorder, r.request)
		if r.recorder.Code != http.StatusOK {
			t.Fatalf("status %d: %s", r.recorder.Code, r.recorder.Body.String())
		}
		if got := r.recorder.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Errorf("Cache-Control = %q", got)
		}
		var result struct{ URL string }
		if err := json.Unmarshal(r.recorder.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.URL != want {
			t.Errorf("scope=%s anchor=%d: URL = %q, want %q", scope, anchor, result.URL, want)
		}
	}

	scope := fmt.Sprintf("feed:%d", f.feed.ID)
	update(model.EntryStatusRead, a, b)
	check(scope, 0, f.h.routePath("/unread/feed/%d/entry/%d", f.feed.ID, c))
	check(scope, a, f.h.routePath("/unread/feed/%d/entry/%d", f.feed.ID, c))
	check(scope, c, f.h.routePath("/unread/feed/%d/entry/%d", visibleFeed.ID, otherID))
	update(model.EntryStatusUnread, b)
	check(scope, c, f.h.routePath("/unread/feed/%d/entry/%d", f.feed.ID, b))
	update(model.EntryStatusRead, c)
	categoryScope := fmt.Sprintf("category:%d", f.feed.Category.ID)
	check(categoryScope, a, f.h.routePath("/unread/category/%d/entry/%d", f.feed.Category.ID, otherID))
	update(model.EntryStatusRead, otherID, b)
	check(scope, c, "")
	check("all", 0, "")
	check(fmt.Sprintf("feed:%d", hiddenFeed.ID), 0, f.h.routePath("/unread/feed/%d/entry/%d", hiddenFeed.ID, hiddenID))

	anchor, err := f.store.NewEntryQueryBuilder(f.user.ID).WithEntryIDs(a).GetEntry()
	if err != nil || anchor == nil || anchor.Status != model.EntryStatusRead {
		t.Fatalf("unread lookup changed the anchor: %v, %v", anchor, err)
	}
	anonymous := httptest.NewRecorder()
	f.h.showReederNextUnread(anonymous, httptest.NewRequest(http.MethodGet, "/reeder/next-unread", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated status = %d, want 401", anonymous.Code)
	}
}
