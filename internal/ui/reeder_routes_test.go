// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	uiTemplate "miniflux.app/v2/internal/template"
	"miniflux.app/v2/internal/ui/static"
)

type reederRouteFixture struct {
	h       *handler
	store   *storage.Storage
	user    *model.User
	session *model.WebSession
	feed    *model.Feed
	entries []*model.Entry
}

func TestReederAllAndFeedStarredRoutes(t *testing.T) {
	fixture := newReederRouteFixture(t)

	all := fixture.request(t, "GET", "/entries/all", nil)
	fixture.h.showAllEntriesPage(all.recorder, all.request)
	if all.recorder.Code != http.StatusOK {
		t.Fatalf("all list status = %d; body=%s", all.recorder.Code, all.recorder.Body.String())
	}
	if body := all.recorder.Body.String(); !strings.Contains(body, "/entries/all/entry/") {
		t.Errorf("all list does not link to all-entry route: %s", body)
	}

	starred := fixture.request(t, "GET", "/feed/1/entries/starred", map[string]string{"feedID": strconv.FormatInt(fixture.feed.ID, 10)})
	fixture.h.showFeedEntriesStarredPage(starred.recorder, starred.request)
	if starred.recorder.Code != http.StatusOK {
		t.Fatalf("feed starred status = %d; body=%s", starred.recorder.Code, starred.recorder.Body.String())
	}
	body := starred.recorder.Body.String()
	if strings.Contains(body, fixture.entries[2].Title) {
		t.Errorf("starred feed list included unstarred entry %q", fixture.entries[2].Title)
	}
	if !strings.Contains(body, "/starred/feed/") {
		t.Errorf("starred feed list lacks starred entry route: %s", body)
	}
}

func TestReederAllEntryMarksReadAndBuildsPagination(t *testing.T) {
	fixture := newReederRouteFixture(t)
	fixture.user.MarkReadOnView = true
	if err := fixture.store.UpdateUser(fixture.user); err != nil {
		t.Fatalf("update user: %v", err)
	}

	entry := fixture.entries[0]
	page := fixture.request(t, "GET", "/entries/all/entry/"+strconv.FormatInt(entry.ID, 10), map[string]string{"entryID": strconv.FormatInt(entry.ID, 10)})
	fixture.h.showAllEntryPage(page.recorder, page.request)
	if page.recorder.Code != http.StatusOK {
		t.Fatalf("all entry status = %d; body=%s", page.recorder.Code, page.recorder.Body.String())
	}
	body := page.recorder.Body.String()
	if !strings.Contains(body, "/entries/all/entry/") {
		t.Errorf("entry page lacks all-list pagination route: %s", body)
	}
	fetched, err := fixture.store.NewEntryQueryBuilder(fixture.user.ID).WithEntryIDs(entry.ID).GetEntry()
	if err != nil {
		t.Fatalf("fetch updated entry: %v", err)
	}
	if fetched.Status != model.EntryStatusRead {
		t.Errorf("entry status = %q, want read", fetched.Status)
	}
}

func TestReederStarredFeedEntryRejectsInvalidScope(t *testing.T) {
	fixture := newReederRouteFixture(t)
	entry := fixture.entries[0]

	for _, test := range []struct {
		name   string
		params map[string]string
	}{
		{"malformed feed", map[string]string{"feedID": "nope", "entryID": int64String(entry.ID)}},
		{"zero feed", map[string]string{"feedID": "0", "entryID": int64String(entry.ID)}},
		{"malformed entry", map[string]string{"feedID": int64String(fixture.feed.ID), "entryID": "nope"}},
		{"zero entry", map[string]string{"feedID": int64String(fixture.feed.ID), "entryID": "0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := fixture.request(t, "GET", "/starred/feed/x/entry/y", test.params)
			fixture.h.showStarredFeedEntryPage(page.recorder, page.request)
			if page.recorder.Code != 404 {
				t.Errorf("status = %d, want 404", page.recorder.Code)
			}
			fetched, err := fixture.store.NewEntryQueryBuilder(fixture.user.ID).WithEntryIDs(entry.ID).GetEntry()
			if err != nil {
				t.Fatalf("fetch entry: %v", err)
			}
			if fetched.Status != "unread" {
				t.Errorf("entry mutated to %q after rejected scope", fetched.Status)
			}
		})
	}

	otherFeedID := fixture.feed.ID + 9999
	page := fixture.request(t, "GET", "/starred/feed/wrong/entry/selected", map[string]string{"feedID": strconv.FormatInt(otherFeedID, 10), "entryID": strconv.FormatInt(entry.ID, 10)})
	fixture.h.showStarredFeedEntryPage(page.recorder, page.request)
	if page.recorder.Code != 404 {
		t.Errorf("wrong-feed status = %d, want 404", page.recorder.Code)
	}
}

func TestReederStarredFeedEntryUsesStarredPagination(t *testing.T) {
	fixture := newReederRouteFixture(t)
	entry := fixture.entries[0]
	params := map[string]string{
		"feedID":  strconv.FormatInt(fixture.feed.ID, 10),
		"entryID": strconv.FormatInt(entry.ID, 10),
	}
	page := fixture.request(t, "GET", "/starred/feed/1/entry/1", params)
	fixture.h.showStarredFeedEntryPage(page.recorder, page.request)
	if page.recorder.Code != http.StatusOK {
		t.Fatalf("starred feed entry status = %d; body=%s", page.recorder.Code, page.recorder.Body.String())
	}
	if body := page.recorder.Body.String(); !strings.Contains(body, "/starred/feed/") {
		t.Errorf("starred feed entry lacks filtered sibling route: %s", body)
	}
}

func newReederRouteFixture(t *testing.T) *reederRouteFixture {
	t.Helper()
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })
	store := newReederUITestStore(t)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "routes", Password: "password"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	user.Theme = "reeder"
	if err := store.UpdateUser(user); err != nil {
		t.Fatalf("update user: %v", err)
	}
	category, err := store.FirstCategory(user.ID)
	if err != nil {
		t.Fatalf("first category: %v", err)
	}
	feed := &model.Feed{UserID: user.ID, Category: category, Title: "Route Feed", FeedURL: "https://example.org/routes", SiteURL: "https://example.org"}
	if err := store.CreateFeed(feed); err != nil {
		t.Fatalf("create feed: %v", err)
	}

	entries := make([]*model.Entry, 0, 3)
	for i, title := range []string{"First", "Second", "Not starred"} {
		entry := model.NewEntry()
		entry.Hash = "route-" + strconv.Itoa(i)
		entry.Title = title
		entry.URL = "https://example.org/route-" + strconv.Itoa(i)
		entry.Content = "<p>Route content</p><img src=\"https://example.org/route-" + strconv.Itoa(i) + ".jpg\">"
		entry.Date = time.Now().Add(time.Duration(i) * time.Minute)
		if _, err := store.InsertEntryForFeed(user.ID, feed.ID, entry); err != nil {
			t.Fatalf("insert entry: %v", err)
		}
		entries = append(entries, entry)
	}
	if err := store.SetEntriesStarredState(user.ID, []int64{entries[0].ID, entries[1].ID}, true); err != nil {
		t.Fatalf("star entries: %v", err)
	}

	if err := static.GenerateStylesheetsBundles(); err != nil {
		t.Fatalf("stylesheets: %v", err)
	}
	if err := static.GenerateJavascriptBundles(false); err != nil {
		t.Fatalf("javascript: %v", err)
	}
	if err := static.GenerateBinaryBundles(); err != nil {
		t.Fatalf("binary: %v", err)
	}
	tpl := uiTemplate.NewEngine("")
	tpl.ParseTemplates()
	session := &model.WebSession{}
	session.SetUser(user)
	return &reederRouteFixture{h: &handler{store: store, tpl: tpl}, store: store, user: user, session: session, feed: feed, entries: entries}
}

type reederRequest struct {
	request  *http.Request
	recorder *httptest.ResponseRecorder
}

func (f *reederRouteFixture) request(t *testing.T, method, target string, params map[string]string) reederRequest {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for key, value := range params {
		req.SetPathValue(key, value)
	}
	req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, f.session))
	return reederRequest{request: req, recorder: httptest.NewRecorder()}
}
