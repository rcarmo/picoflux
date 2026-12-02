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

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	uiTemplate "miniflux.app/v2/internal/template"
	"miniflux.app/v2/internal/ui/static"
)

func TestShowReederSourcesRequiresSessionAuthentication(t *testing.T) {
	h := &handler{basePath: ""}
	res := httptest.NewRecorder()
	h.showReederSources(res, httptest.NewRequest(http.MethodGet, "/reeder/sources", nil))

	if res.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusFound)
	}
	if location := res.Header().Get("Location"); !strings.HasPrefix(location, "/?redirect_url=") {
		t.Errorf("redirect location = %q, want login redirect", location)
	}
}

func TestShowReederSourcesValidatesFilterAndScope(t *testing.T) {
	session := &model.WebSession{}
	session.SetUser(&model.User{ID: 1, Language: "en_US", Theme: "reeder"})
	for _, raw := range []string{
		"/reeder/sources?filter=invalid",
		"/reeder/sources?scope=category:not-an-id",
	} {
		req := httptest.NewRequest(http.MethodGet, raw, nil)
		req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, session))
		res := httptest.NewRecorder()
		(&handler{}).showReederSources(res, req)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s status = %d, want %d", raw, res.Code, http.StatusBadRequest)
		}
	}
}

func TestShowReederSourcesBindsConditionalResponsesToAuthenticatedScope(t *testing.T) {
	fixture := newReederRouteFixture(t)

	other, err := fixture.store.CreateUser(&model.UserCreationRequest{Username: "conditional-other", Password: "password"})
	if err != nil {
		t.Fatalf("create second user: %v", err)
	}
	other.Theme = "reeder"
	if err := fixture.store.UpdateUser(other); err != nil {
		t.Fatalf("update second user: %v", err)
	}
	category, err := fixture.store.FirstCategory(other.ID)
	if err != nil {
		t.Fatalf("second user category: %v", err)
	}
	otherFeed := &model.Feed{UserID: other.ID, Category: category, Title: "Confidential second-account feed", FeedURL: "https://example.org/private.xml", SiteURL: "https://example.org"}
	if err := fixture.store.CreateFeed(otherFeed); err != nil {
		t.Fatalf("create second user feed: %v", err)
	}
	// History only shows feeds with a read entry, so seed both accounts.
	entry := model.NewEntry()
	entry.Hash = "conditional-other"
	entry.Title = "Other account entry"
	entry.URL = "https://example.org/private-entry"
	if _, err := fixture.store.InsertEntryForFeed(other.ID, otherFeed.ID, entry); err != nil {
		t.Fatalf("insert second user entry: %v", err)
	}
	if err := fixture.store.SetEntriesStatus(other.ID, []int64{entry.ID}, model.EntryStatusRead); err != nil {
		t.Fatalf("mark second user entry as read: %v", err)
	}
	if err := fixture.store.SetEntriesStatus(fixture.user.ID, []int64{fixture.entries[0].ID}, model.EntryStatusRead); err != nil {
		t.Fatalf("mark first user entry as read: %v", err)
	}
	otherSession := &model.WebSession{}
	otherSession.SetUser(other)
	first := fixture.request(t, http.MethodGet, "/reeder/sources?filter=history&scope=all", nil)
	fixture.h.showReederSources(first.recorder, first.request)
	if first.recorder.Code != http.StatusOK {
		t.Fatalf("first account status = %d; body=%s", first.recorder.Code, first.recorder.Body.String())
	}
	if body := first.recorder.Body.String(); !strings.Contains(body, fixture.feed.Title) || strings.Contains(body, otherFeed.Title) {
		t.Fatalf("first account fragment contains wrong account data: %s", body)
	}
	firstETag := first.recorder.Header().Get("ETag")
	if firstETag == "" {
		t.Fatal("first account response has no ETag")
	}

	secondReq := httptest.NewRequest(http.MethodGet, "/reeder/sources?filter=history&scope=all", nil)
	secondReq.Header.Set("If-None-Match", firstETag)
	secondReq = secondReq.WithContext(context.WithValue(secondReq.Context(), request.WebSessionContextKey, otherSession))
	secondRes := httptest.NewRecorder()
	fixture.h.showReederSources(secondRes, secondReq)
	if secondRes.Code != http.StatusOK {
		t.Fatalf("second account conditional status = %d, want %d; body=%s", secondRes.Code, http.StatusOK, secondRes.Body.String())
	}
	if secondRes.Header().Get("ETag") == firstETag {
		t.Fatalf("accounts share ETag %q", firstETag)
	}
	if got := secondRes.Header().Get("Vary"); !strings.Contains(got, "Cookie") || !strings.Contains(got, "Accept-Encoding") {
		t.Fatalf("Vary = %q, want Cookie and Accept-Encoding", got)
	}
	if body := secondRes.Body.String(); strings.Contains(body, fixture.feed.Title) || !strings.Contains(body, otherFeed.Title) {
		t.Fatalf("second account fragment contains wrong account data: %s", body)
	}

	foreignScopeReq := httptest.NewRequest(http.MethodGet, "/reeder/sources?filter=history&scope=feed:"+formatID(fixture.feed.ID), nil)
	foreignScopeReq.Header.Set("If-None-Match", firstETag)
	foreignScopeReq = foreignScopeReq.WithContext(context.WithValue(foreignScopeReq.Context(), request.WebSessionContextKey, otherSession))
	foreignScopeRes := httptest.NewRecorder()
	fixture.h.showReederSources(foreignScopeRes, foreignScopeReq)
	if foreignScopeRes.Code != http.StatusNotFound {
		t.Fatalf("foreign conditional scope status = %d, want %d; body=%s", foreignScopeRes.Code, http.StatusNotFound, foreignScopeRes.Body.String())
	}
}

func TestReederListAndSourceValidatorsShareRequestStartVersion(t *testing.T) {
	fixture := newReederRouteFixture(t)
	const startVersion uint64 = 123456

	list := fixture.request(t, http.MethodGet, "/entries/all", nil)
	list.request = list.request.WithContext(context.WithValue(list.request.Context(), request.ReederListVersionContextKey, startVersion))
	fixture.h.showAllEntriesPage(list.recorder, list.request)
	if list.recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d; body=%s", list.recorder.Code, list.recorder.Body.String())
	}
	token := fixture.store.ReederListValidator(startVersion, fixture.user.ID, fixture.user.Language, "all", "all")
	if body := list.recorder.Body.String(); !strings.Contains(body, `data-list-validator="`+token+`"`) {
		t.Fatalf("list did not use request-start validator %q", token)
	}

	source := fixture.request(t, http.MethodGet, "/reeder/sources?filter=all&scope=all", nil)
	source.request = source.request.WithContext(context.WithValue(source.request.Context(), request.ReederListVersionContextKey, startVersion))
	fixture.h.showReederSources(source.recorder, source.request)
	if got, want := source.recorder.Header().Get("ETag"), `"`+token+`"`; got != want {
		t.Fatalf("source ETag = %q, want %q", got, want)
	}
}

func TestReederHistoryBadgeExcludesHiddenUnreadEntries(t *testing.T) {
	fixture := newReederRouteFixture(t)
	fixture.feed.HideGlobally = true
	if err := fixture.store.UpdateFeed(fixture.feed); err != nil {
		t.Fatalf("hide feed: %v", err)
	}
	page := fixture.request(t, http.MethodGet, "/reeder/sources?filter=history&scope=all", nil)
	fixture.h.showReederSources(page.recorder, page.request)
	if page.recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", page.recorder.Code, page.recorder.Body.String())
	}
	if !strings.Contains(page.recorder.Body.String(), `class="rc-src smart selected" href="/history"`) {
		t.Fatalf("history source link missing: %s", page.recorder.Body.String())
	}
	body := page.recorder.Body.String()
	start := strings.Index(body, `class="rc-src smart selected"`)
	end := strings.Index(body[start:], "</a>")
	if start < 0 || end < 0 || !strings.Contains(body[start:start+end], `<span class="rc-count">0</span>`) {
		t.Fatalf("hidden all-unread fixture history badge was not 0: %s", body)
	}
}

func TestParseReederSourcesFilterAcceptsHistory(t *testing.T) {
	for _, filter := range []string{"unread", "starred", "all", "history"} {
		got, err := parseReederSourcesFilter(filter)
		if err != nil || got != filter {
			t.Errorf("filter %q => %q, %v", filter, got, err)
		}
	}
}

func TestShowReederSourcesRendersFragment(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })
	store := newReederUITestStore(t)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "sources", Password: "password"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	category, err := store.CreateCategory(user.ID, &model.CategoryCreationRequest{Title: "Folder"})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	feed := &model.Feed{UserID: user.ID, Category: category, Title: "Example Feed", FeedURL: "https://example.org/feed", SiteURL: "https://example.org"}
	if err := store.CreateFeed(feed); err != nil {
		t.Fatalf("create feed: %v", err)
	}

	if err := static.GenerateStylesheetsBundles(); err != nil {
		t.Fatalf("GenerateStylesheetsBundles: %v", err)
	}
	if err := static.GenerateJavascriptBundles(false); err != nil {
		t.Fatalf("GenerateJavascriptBundles: %v", err)
	}
	if err := static.GenerateBinaryBundles(); err != nil {
		t.Fatalf("GenerateBinaryBundles: %v", err)
	}
	engine := uiTemplate.NewEngine("")
	engine.ParseTemplates()

	session := &model.WebSession{}
	session.SetUser(user)
	req := httptest.NewRequest(http.MethodGet, "/reeder/sources?filter=starred&scope=feed:"+formatID(feed.ID), nil)
	req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, session))
	res := httptest.NewRecorder()
	(&handler{store: store, tpl: engine}).showReederSources(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", res.Code, http.StatusOK, res.Body.String())
	}
	body := res.Body.String()
	for _, want := range []string{`class="rc-source-list"`, `data-filter="starred"`, `data-scope="feed:`, "Example Feed", "selected"} {
		if !strings.Contains(body, want) {
			t.Errorf("fragment is missing %q: %s", want, body)
		}
	}
	if strings.Contains(body, "<!DOCTYPE") || strings.Contains(body, "<html") {
		t.Errorf("endpoint rendered a full layout instead of a fragment: %s", body)
	}
	feedLink := `href="/feed/` + formatID(feed.ID) + `/entries/starred"`
	if count := strings.Count(body, feedLink); count != 1 || !strings.Contains(body, `class="rc-src child selected" `+feedLink) {
		t.Errorf("selected feed should have exactly one link nested in its folder: %s", body)
	}

	folderMarker := `data-reeder-folder="` + formatID(category.ID) + `"`
	for _, filter := range []string{"unread", "all"} {
		req := httptest.NewRequest(http.MethodGet, "/reeder/sources?filter="+filter+"&scope=feed:"+formatID(feed.ID), nil)
		req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, session))
		res := httptest.NewRecorder()
		(&handler{store: store, tpl: engine}).showReederSources(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("%s fragment status = %d; body=%s", filter, res.Code, res.Body.String())
		}
		if visible := strings.Contains(res.Body.String(), folderMarker); visible != (filter == "all") {
			t.Errorf("%s fragment has empty folder = %t: %s", filter, visible, res.Body.String())
		}
	}

	historyReq := httptest.NewRequest(http.MethodGet, "/reeder/sources?filter=history&scope=all", nil)
	historyReq = historyReq.WithContext(context.WithValue(historyReq.Context(), request.WebSessionContextKey, session))
	historyRes := httptest.NewRecorder()
	(&handler{store: store, tpl: engine}).showReederSources(historyRes, historyReq)
	if historyRes.Code != http.StatusOK {
		t.Fatalf("history fragment status = %d; body=%s", historyRes.Code, historyRes.Body.String())
	}
	if !strings.Contains(historyRes.Body.String(), `data-filter="history"`) || !strings.Contains(historyRes.Body.String(), `href="/history"`) {
		t.Errorf("history fragment lacks history marker/link: %s", historyRes.Body.String())
	}
	etag := historyRes.Header().Get("ETag")
	if got := historyRes.Header().Get("Vary"); got != "Cookie, Accept-Encoding" {
		t.Fatalf("fragment Vary = %q, want Cookie, Accept-Encoding", got)
	}
	if etag == "" {
		t.Fatal("history fragment is missing ETag")
	}
	conditionalReq := httptest.NewRequest(http.MethodGet, "/reeder/sources?filter=history&scope=all", nil)
	conditionalReq.Header.Set("If-None-Match", `"unrelated", W/`+etag)
	conditionalReq.Header.Set("Accept-Encoding", "gzip")
	conditionalReq = conditionalReq.WithContext(context.WithValue(conditionalReq.Context(), request.WebSessionContextKey, session))
	conditionalRes := httptest.NewRecorder()
	(&handler{store: store, tpl: engine}).showReederSources(conditionalRes, conditionalReq)
	if conditionalRes.Code != http.StatusNotModified || conditionalRes.Body.Len() != 0 {
		t.Errorf("conditional fragment = %d body %d, want 304 empty", conditionalRes.Code, conditionalRes.Body.Len())
	}
	if conditionalRes.Header().Get("Vary") != "Cookie, Accept-Encoding" {
		t.Errorf("304 Vary = %q", conditionalRes.Header().Get("Vary"))
	}
}

func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
