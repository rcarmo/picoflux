// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package view

import (
	"net/http/httptest"
	"testing"
)

func TestReederCanonicalListDestinations(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		feedID     string
		category   string
		entryID    string
		wantList   string
		wantView   string
		wantFilter string
	}{
		{"global unread", "/unread/entry/3", "", "", "3", "/unread", "article", "unread"},
		{"global starred", "/starred/entry/3", "", "", "3", "/starred", "article", "starred"},
		{"global history", "/history/entry/3", "", "", "3", "/history", "article", "history"},
		{"global all", "/entries/all/entry/3", "", "", "3", "/entries/all", "article", "all"},
		{"feed unread", "/feed/7/entries", "7", "", "", "/feed/7/entries", "list", "unread"},
		{"feed unread entry", "/unread/feed/7/entry/3", "7", "", "3", "/feed/7/entries", "article", "unread"},
		{"feed all entry", "/feed/7/entry/3", "7", "", "3", "/feed/7/entries/all", "article", "all"},
		{"feed starred entry", "/starred/feed/7/entry/3", "7", "", "3", "/feed/7/entries/starred", "article", "starred"},
		{"category unread entry", "/unread/category/9/entry/3", "", "9", "3", "/category/9/entries", "article", "unread"},
		{"category all entry", "/category/9/entry/3", "", "9", "3", "/category/9/entries/all", "article", "all"},
		{"category starred entry", "/starred/category/9/entry/3", "", "9", "3", "/category/9/entries/starred", "article", "starred"},
		{"search all", "/search/entry/3?q=hello%20world", "", "", "3", "/search?q=hello+world", "article", "all"},
		{"search unread", "/search/entry/3?q=hello%20world&unread=1", "", "", "3", "/search?q=hello+world&unread=1", "article", "unread"},
		{"tag entry", "/tags/hello%20world/entry/3", "", "", "3", "/tags/hello%20world/entries/all", "article", "all"},
		{"entries tag entry", "/tags/entries/entry/3", "", "", "3", "/tags/entries/entries/all", "article", "all"},
		{"slash tag entry", "/tags/area%2Fbackend/entry/3", "", "", "3", "/tags/area%2Fbackend/entries/all", "article", "all"},
		{"shared public entry", "/share/share-code", "", "", "", "/entries/all", "article", "all"},
		{"sources landing", "/sources", "", "", "", "/unread", "sources", "unread"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", test.url, nil)
			if test.feedID != "" {
				req.SetPathValue("feedID", test.feedID)
			}
			if test.category != "" {
				req.SetPathValue("categoryID", test.category)
			}
			if test.entryID != "" {
				req.SetPathValue("entryID", test.entryID)
			}
			got := reederLayoutForRequest(req)
			if got.listURL != test.wantList || got.view != test.wantView || got.filter != test.wantFilter {
				t.Errorf("layout = list %q view %q filter %q, want %q %q %q", got.listURL, got.view, got.filter, test.wantList, test.wantView, test.wantFilter)
			}
			wantScopeType, wantScopeID := "all", int64(0)
			if test.feedID != "" {
				wantScopeType, wantScopeID = "feed", 7
			} else if test.category != "" {
				wantScopeType, wantScopeID = "category", 9
			}
			if got.scopeType != wantScopeType || got.scopeID != wantScopeID {
				t.Errorf("layout scope = %s:%d, want %s:%d", got.scopeType, got.scopeID, wantScopeType, wantScopeID)
			}
		})
	}
}

func TestWithOffsetPreservesQuery(t *testing.T) {
	if got := withOffset("/search?q=hello+world&unread=1", 50); got != "/search?offset=50&q=hello+world&unread=1" {
		t.Errorf("withOffset = %q", got)
	}
}
