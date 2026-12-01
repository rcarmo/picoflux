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
		{"feed unread", "/feed/7/entries", "7", "", "", "/feed/7/entries", "list", "unread"},
		{"feed unread entry", "/unread/feed/7/entry/3", "7", "", "3", "/feed/7/entries", "article", "unread"},
		{"feed all entry", "/feed/7/entry/3", "7", "", "3", "/feed/7/entries/all", "article", "all"},
		{"feed starred entry", "/starred/feed/7/entry/3", "7", "", "3", "/feed/7/entries/starred", "article", "starred"},
		{"category all entry", "/category/9/entry/3", "", "9", "3", "/category/9/entries/all", "article", "all"},
		{"global all entry", "/entries/all/entry/3", "", "", "3", "/entries/all", "article", "all"},
		{"search all", "/search/entry/3?q=hello%20world", "", "", "3", "/search?q=hello+world", "article", "all"},
		{"search unread", "/search/entry/3?q=hello%20world&unread=1", "", "", "3", "/search?q=hello+world&unread=1", "article", "unread"},
		{"tag entry", "/tags/hello%20world/entry/3", "", "", "3", "/tags/hello%20world/entries/all", "article", "all"},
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
		})
	}
}

func TestWithOffsetPreservesQuery(t *testing.T) {
	if got := withOffset("/search?q=hello+world&unread=1", 50); got != "/search?offset=50&q=hello+world&unread=1" {
		t.Errorf("withOffset = %q", got)
	}
}
