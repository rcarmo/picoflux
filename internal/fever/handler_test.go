// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package fever

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/database"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
)

func TestFeverItemsAndMarksSQLite(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })

	db, err := database.NewConnectionPool(filepath.Join(t.TempDir(), "fever.db"), 1, 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := storage.NewStorage(db)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "reader", Password: "test-password"})
	if err != nil {
		t.Fatal(err)
	}
	category, err := store.FirstCategory(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	feed := &model.Feed{UserID: user.ID, Category: category, Title: "Feed", FeedURL: "https://example.org/feed"}
	if err := store.CreateFeed(feed); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	insert := func(title string, date time.Time) int64 {
		t.Helper()
		entry := model.NewEntry()
		entry.Title, entry.Hash, entry.Date = title, title, date
		entry.URL, entry.Content = "https://example.org/"+title, "<p>Article</p>"
		if _, err := store.InsertEntryForFeed(user.ID, feed.ID, entry); err != nil {
			t.Fatal(err)
		}
		return entry.ID
	}
	// Insert in reverse publication order to distinguish ID order from date order.
	newerID := insert("newer", cutoff.Add(time.Hour))
	olderID := insert("older", cutoff.Add(-time.Hour))

	handler := NewHandler(store)
	call := func(params string, result any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/fever/?"+params, nil)
		req = req.WithContext(context.WithValue(req.Context(), request.UserIDContextKey, user.ID))
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != http.StatusOK {
			t.Fatalf("%s: unexpected HTTP status %d: %s", params, resp.Code, resp.Body)
		}
		if err := json.Unmarshal(resp.Body.Bytes(), result); err != nil {
			t.Fatalf("%s: %v", params, err)
		}
	}
	getItems := func(params string, wantIDs ...int64) []item {
		t.Helper()
		var result itemsResponse
		call(params, &result)
		var ids []int64
		for _, entry := range result.Items {
			ids = append(ids, entry.ID)
		}
		if result.Authenticated != 1 || result.Total != 2 || result.Items == nil || !slices.Equal(ids, wantIDs) {
			t.Fatalf("%s: want IDs %v in a non-null array and total 2; got %+v", params, wantIDs, result)
		}
		return result.Items
	}
	mark := func(params string) {
		t.Helper()
		var result baseResponse
		call(params, &result)
		if result.Authenticated != 1 {
			t.Fatalf("%s: expected authenticated response, got %+v", params, result)
		}
	}

	getItems("items", newerID, olderID)
	getItems("items&max_id=0", olderID, newerID)
	getItems("items&with_ids=")
	getItems("items&with_ids=0,invalid,-1")
	getItems("items&with_ids=invalid,"+strconv.FormatInt(olderID, 10), olderID)

	var icons faviconsResponse
	call("favicons", &icons)
	if icons.Favicons == nil || len(icons.Favicons) != 0 {
		t.Fatalf("expected an empty favicon array, got %+v", icons)
	}

	for _, params := range []string{"mark=group&as=read", "mark=group&as=read&id=invalid", "mark=item&as=read&id=0", "mark=feed&as=read&id=0"} {
		mark(params)
	}
	for _, entry := range getItems("items", newerID, olderID) {
		if entry.IsRead != 0 {
			t.Fatalf("invalid mark changed item %d", entry.ID)
		}
	}
	mark("mark=group&as=read&id=0&before=" + strconv.FormatInt(cutoff.Unix(), 10))
	entries := getItems("items", newerID, olderID)
	if entries[0].IsRead != 0 || entries[1].IsRead != 1 {
		t.Fatalf("only the older item should be read, got %+v", entries)
	}

	for _, params := range []string{
		"mark=feed&as=read&id=" + strconv.FormatInt(feed.ID, 10),
		"mark=feed&as=read&id=" + strconv.FormatInt(feed.ID, 10) + "&before=invalid",
		"mark=group&as=read&id=" + strconv.FormatInt(category.ID, 10),
		"mark=group&as=read&id=" + strconv.FormatInt(category.ID, 10) + "&before=-1",
	} {
		if err := store.SetEntriesStatus(user.ID, []int64{newerID, olderID}, model.EntryStatusUnread); err != nil {
			t.Fatal(err)
		}
		mark(params)
		for _, entry := range getItems("items", newerID, olderID) {
			if entry.IsRead != 1 {
				t.Fatalf("%s should treat omitted/invalid before as all current items, got %+v", params, entry)
			}
		}
	}

	if err := store.SetEntriesStatus(user.ID, []int64{newerID, olderID}, model.EntryStatusUnread); err != nil {
		t.Fatal(err)
	}
	mark("mark=feed&as=read&id=-1&before=invalid")
	for _, entry := range getItems("items", newerID, olderID) {
		if entry.IsRead != 0 {
			t.Fatalf("invalid feed ID changed an item: %+v", entry)
		}
	}

	for _, update := range []struct {
		state string
		want  int
	}{{"saved", 1}, {"unsaved", 0}} {
		params := "mark=item&id=" + strconv.FormatInt(newerID, 10) + "&as=" + update.state
		mark(params)
		mark(params)
		if got := getItems("items", newerID, olderID)[0].IsSaved; got != update.want {
			t.Fatalf("repeated mark as %s: got is_saved=%d, want %d", update.state, got, update.want)
		}
	}
}
