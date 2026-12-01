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
}

func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
