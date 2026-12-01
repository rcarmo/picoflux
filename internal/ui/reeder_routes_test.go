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

func TestReederArticleRendersWithEmptyCompanionList(t *testing.T) {
	for _, test := range []struct {
		name      string
		path      string
		run       func(*reederRouteFixture, *httptest.ResponseRecorder, *http.Request)
		params    func(*reederRouteFixture) map[string]string
		prep      func(*testing.T, *reederRouteFixture)
		wantEmpty bool
	}{
		{"history hidden feed with zero unread", "/history/entry/", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showReadEntryPage(w, r)
		}, func(f *reederRouteFixture) map[string]string {
			return map[string]string{"entryID": int64String(f.entries[0].ID)}
		}, func(t *testing.T, f *reederRouteFixture) {
			ids := entryIDs(f.entries)
			if err := f.store.SetEntriesStatus(f.user.ID, ids, model.EntryStatusRead); err != nil {
				t.Fatalf("mark all read: %v", err)
			}
			f.feed.HideGlobally = true
			if err := f.store.UpdateFeed(f.feed); err != nil {
				t.Fatalf("hide feed: %v", err)
			}
		}, false},
		{"unstarred entry with zero unread", "/starred/entry/", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showStarredEntryPage(w, r)
		}, func(f *reederRouteFixture) map[string]string {
			return map[string]string{"entryID": int64String(f.entries[0].ID)}
		}, func(t *testing.T, f *reederRouteFixture) {
			ids := entryIDs(f.entries)
			if err := f.store.SetEntriesStatus(f.user.ID, ids, model.EntryStatusRead); err != nil {
				t.Fatalf("mark all read: %v", err)
			}
			if err := f.store.SetEntriesStarredState(f.user.ID, ids, false); err != nil {
				t.Fatalf("unstar all: %v", err)
			}
		}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newReederRouteFixture(t)
			test.prep(t, fixture)
			id := fixture.entries[0].ID
			page := fixture.request(t, http.MethodGet, test.path+int64String(id), test.params(fixture))
			var panicValue any
			func() {
				defer func() { panicValue = recover() }()
				test.run(fixture, page.recorder, page.request)
			}()
			if panicValue != nil {
				t.Fatalf("render panicked for empty companion list: %v", panicValue)
			}
			if page.recorder.Code != http.StatusOK {
				t.Fatalf("status = %d; body=%s", page.recorder.Code, page.recorder.Body.String())
			}
			body := page.recorder.Body.String()
			if !strings.Contains(body, `class="rc-doc"`) || strings.Contains(body, `class="rc-empty"`) != test.wantEmpty {
				t.Fatalf("article/list panes not rendered safely (empty=%v): %s", test.wantEmpty, body)
			}
		})
	}
}

func TestReederSlashTagCompanionList(t *testing.T) {
	fixture := newReederRouteFixture(t)
	entry := model.NewEntry()
	entry.Hash = "slash-tag-companion"
	entry.Title = "Slash tag companion"
	entry.URL = "https://example.org/slash-tag"
	entry.Content = "<p>Slash tag</p>"
	entry.Date = time.Now()
	entry.Tags = []string{"area/backend"}
	if _, err := fixture.store.InsertEntryForFeed(fixture.user.ID, fixture.feed.ID, entry); err != nil {
		t.Fatalf("insert tagged entry: %v", err)
	}

	params := map[string]string{"tagName": "area/backend", "entryID": int64String(entry.ID)}
	page := fixture.request(t, http.MethodGet, "/tags/area%2Fbackend/entry/"+int64String(entry.ID), params)
	fixture.h.showTagEntryPage(page.recorder, page.request)
	if page.recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", page.recorder.Code, page.recorder.Body.String())
	}
	body := page.recorder.Body.String()
	if !strings.Contains(body, `data-entry-id="`+int64String(entry.ID)+`"`) || strings.Contains(body, `class="rc-empty"`) {
		t.Fatalf("slash-tag article lacks companion entry or is empty: %s", body)
	}
	if !strings.Contains(body, `/tags/area%2Fbackend/entry/`) {
		t.Fatalf("slash-tag row URL lost escaped tag: %s", body)
	}
}

func TestEntryPaginationRespectsReederListTieOrderWithoutChangingLegacyThemes(t *testing.T) {
	routes := []struct {
		name    string
		run     func(*reederRouteFixture, *httptest.ResponseRecorder, *http.Request)
		target  func(*reederRouteFixture, int64) (string, map[string]string)
		prepare func(*testing.T, *reederRouteFixture, []*model.Entry)
	}{
		{"unread", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showUnreadEntryPage(w, r)
		}, func(f *reederRouteFixture, id int64) (string, map[string]string) {
			return "/unread/entry/" + int64String(id), map[string]string{"entryID": int64String(id)}
		}, nil},
		{"starred", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showStarredEntryPage(w, r)
		}, func(f *reederRouteFixture, id int64) (string, map[string]string) {
			return "/starred/entry/" + int64String(id), map[string]string{"entryID": int64String(id)}
		}, func(t *testing.T, f *reederRouteFixture, entries []*model.Entry) { starEntries(t, f, entries) }},
		{"history", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showReadEntryPage(w, r)
		}, func(f *reederRouteFixture, id int64) (string, map[string]string) {
			return "/history/entry/" + int64String(id), map[string]string{"entryID": int64String(id)}
		}, func(t *testing.T, f *reederRouteFixture, entries []*model.Entry) {
			if err := f.store.SetEntriesStatus(f.user.ID, entryIDs(entries), model.EntryStatusRead); err != nil {
				t.Fatalf("mark entries read: %v", err)
			}
		}},
		{"feed", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showFeedEntryPage(w, r)
		}, func(f *reederRouteFixture, id int64) (string, map[string]string) {
			return "/feed/" + int64String(f.feed.ID) + "/entry/" + int64String(id), map[string]string{"feedID": int64String(f.feed.ID), "entryID": int64String(id)}
		}, nil},
		{"category", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showCategoryEntryPage(w, r)
		}, func(f *reederRouteFixture, id int64) (string, map[string]string) {
			return "/category/" + int64String(f.feed.Category.ID) + "/entry/" + int64String(id), map[string]string{"categoryID": int64String(f.feed.Category.ID), "entryID": int64String(id)}
		}, nil},
		{"search", func(f *reederRouteFixture, w *httptest.ResponseRecorder, r *http.Request) {
			f.h.showSearchEntryPage(w, r)
		}, func(f *reederRouteFixture, id int64) (string, map[string]string) {
			return "/search/entry/" + int64String(id) + "?q=tied-route-pagination", map[string]string{"entryID": int64String(id)}
		}, nil},
	}

	for _, route := range routes {
		for _, theme := range []string{"reeder", "system_serif"} {
			t.Run(route.name+"/"+theme, func(t *testing.T) {
				fixture := newReederRouteFixture(t)
				fixture.user.Theme = theme
				fixture.user.EntryOrder = "published_at"
				fixture.user.EntryDirection = "desc"
				fixture.user.MarkReadOnView = false
				if err := fixture.store.UpdateUser(fixture.user); err != nil {
					t.Fatalf("update user: %v", err)
				}
				fixture.session.SetTheme(theme)
				entries := insertTiedRouteEntries(t, fixture)
				if route.prepare != nil {
					route.prepare(t, fixture, entries)
				}

				middle := entries[1]
				target, params := route.target(fixture, middle.ID)
				page := fixture.request(t, http.MethodGet, target, params)
				route.run(fixture, page.recorder, page.request)
				if page.recorder.Code != http.StatusOK {
					t.Fatalf("status = %d; body=%s", page.recorder.Code, page.recorder.Body.String())
				}
				body := page.recorder.Body.String()
				want := entries[2].ID
				if theme == "reeder" {
					want = entries[0].ID
				}
				marker := `data-page="next"`
				if theme == "reeder" {
					marker = `data-nav="next"`
				}
				if !nextPaginationLinksTo(body, marker, want) {
					t.Errorf("%s %s next sibling does not point to ID %d; body=%s", route.name, theme, want, body)
				}
			})
		}
	}
}

func insertTiedRouteEntries(t *testing.T, fixture *reederRouteFixture) []*model.Entry {
	t.Helper()
	published := time.Date(2030, time.January, 2, 12, 0, 0, 0, time.UTC)
	entries := make([]*model.Entry, 0, 3)
	for i := range 3 {
		entry := model.NewEntry()
		entry.Hash = "tied-route-" + strconv.Itoa(i) + "-" + time.Now().Format("150405.000")
		entry.Title = "Tied route " + strconv.Itoa(i)
		entry.URL = "https://example.org/tied-route/" + strconv.Itoa(i)
		entry.Content = "<p>tied-route-pagination content</p>"
		entry.Date = published
		if _, err := fixture.store.InsertEntryForFeed(fixture.user.ID, fixture.feed.ID, entry); err != nil {
			t.Fatalf("insert tied entry: %v", err)
		}
		entries = append(entries, entry)
	}
	return entries
}

func starEntries(t *testing.T, fixture *reederRouteFixture, entries []*model.Entry) {
	t.Helper()
	if err := fixture.store.SetEntriesStarredState(fixture.user.ID, entryIDs(entries), true); err != nil {
		t.Fatalf("star entries: %v", err)
	}
}

func entryIDs(entries []*model.Entry) []int64 {
	ids := make([]int64, len(entries))
	for i, entry := range entries {
		ids[i] = entry.ID
	}
	return ids
}

func nextPaginationLinksTo(body, marker string, id int64) bool {
	needle := `href="`
	for _, link := range strings.Split(body, "<a ") {
		if !strings.Contains(link, marker) {
			continue
		}
		start := strings.Index(link, needle)
		if start < 0 {
			continue
		}
		start += len(needle)
		end := strings.Index(link[start:], `"`)
		if end >= 0 && strings.Contains(link[start:start+end], "/"+int64String(id)) {
			return true
		}
	}
	return false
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
