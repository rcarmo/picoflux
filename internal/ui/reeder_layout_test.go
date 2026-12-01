// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strconv"
	"strings"
	"testing"
)

func TestReederServerRenderedLayouts(t *testing.T) {
	fixture := newReederRouteFixture(t)

	t.Run("unread list", func(t *testing.T) {
		page := fixture.request(t, "GET", "/unread", nil)
		fixture.h.showUnreadPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-view="list"`)
		for _, want := range []string{
			`data-pane="sources"`, `data-pane="list"`, `data-pane="article"`,
			`class="rc-row`, `href="/unread/entry/`, `href="/starred"`, `href="/entries/all"`,
			`action="/mark-all-as-read"`, `name="csrf"`, `class="rc-thumb"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("unread Reeder render missing %q", want)
			}
		}
	})

	t.Run("partial pane request omits sources", func(t *testing.T) {
		page := fixture.request(t, "GET", "/unread", nil)
		page.request.Header.Set("X-Reeder-Panes", "list,article")
		fixture.h.showUnreadPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-panes="list,article"`)
		if strings.Contains(body, `class="rc-source-list"`) {
			t.Fatal("partial list/article response unexpectedly rendered the source pane")
		}
		if !strings.Contains(body, `class="rc-row`) || !strings.Contains(body, `data-pane="article"`) {
			t.Fatal("partial response lost the requested list/article panes")
		}
		if got := page.recorder.Header().Get("Vary"); !strings.Contains(got, "X-Reeder-Panes") {
			t.Errorf("partial response Vary = %q, want X-Reeder-Panes", got)
		}
	})

	t.Run("entry includes list and article", func(t *testing.T) {
		entry := fixture.entries[0]
		params := map[string]string{"entryID": int64String(entry.ID)}
		page := fixture.request(t, "GET", "/unread/entry/"+int64String(entry.ID), params)
		fixture.h.showUnreadEntryPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-view="article"`)
		for _, want := range []string{
			`data-pane="sources"`, `data-pane="list"`, `data-pane="article"`,
			`class="rc-row selected`, `class="rc-doc"`, `action="/entry/status"`,
			`action="/entry/star/`, `action="/entry/download/`, `name="redirect_url"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("entry Reeder render missing %q", want)
			}
		}
	})

	t.Run("feed starred filters", func(t *testing.T) {
		params := map[string]string{"feedID": int64String(fixture.feed.ID)}
		page := fixture.request(t, "GET", "/feed/"+int64String(fixture.feed.ID)+"/entries/starred", params)
		fixture.h.showFeedEntriesStarredPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-filter="starred"`)
		for _, want := range []string{
			`href="/feed/` + int64String(fixture.feed.ID) + `/entries"`,
			`href="/feed/` + int64String(fixture.feed.ID) + `/entries/all"`,
			`href="/starred/feed/` + int64String(fixture.feed.ID) + `/entry/`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("feed-starred render missing %q", want)
			}
		}
	})

	t.Run("search includes no-JS form and canonical filters", func(t *testing.T) {
		page := fixture.request(t, "GET", "/search?q=content&unread=1", nil)
		fixture.h.showSearchPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `class="rc-search-inline"`)
		for _, want := range []string{`method="get"`, `name="q"`, `/search?q=content&amp;unread=1`} {
			if !strings.Contains(body, want) {
				t.Errorf("search render missing %q", want)
			}
		}
	})

	t.Run("feed all close returns to all with page", func(t *testing.T) {
		params := map[string]string{"feedID": int64String(fixture.feed.ID), "entryID": int64String(fixture.entries[0].ID)}
		page := fixture.request(t, "GET", "/feed/"+int64String(fixture.feed.ID)+"/entry/"+int64String(fixture.entries[0].ID), params)
		fixture.h.showFeedEntryPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-view="article"`)
		want := `href="/feed/` + int64String(fixture.feed.ID) + `/entries/all"`
		if !strings.Contains(body, want) {
			t.Errorf("feed all close target missing %q", want)
		}
	})

	t.Run("sources landing hides inactive panes at mobile", func(t *testing.T) {
		page := fixture.request(t, "GET", "/sources", nil)
		fixture.h.showReederSourcesPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-view="sources"`)
		if !strings.Contains(body, `<main class="rc"`) || !strings.Contains(body, `aria-current="page"`) {
			t.Errorf("sources landing lacks main landmark or active filter semantics")
		}
	})

	t.Run("settings in management view", func(t *testing.T) {
		page := fixture.request(t, "GET", "/settings", nil)
		fixture.h.showSettingsPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `class="rc-pane-content rc-main"`)
		for _, want := range []string{`id="form-theme"`, `data-view="management"`, `class="rc-pane rc-management" data-pane="article"`, `action="/settings"`} {
			if !strings.Contains(body, want) {
				t.Errorf("settings Reeder render missing %q", want)
			}
		}
	})

	t.Run("new feed returns to sources", func(t *testing.T) {
		page := fixture.request(t, "GET", "/subscribe", nil)
		fixture.h.showAddSubscriptionPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `data-view="management"`)
		for _, want := range []string{`class="rc-btn rc-nav-back" href="/sources"`, `id="main"`, `id="form-url"`, `action="/subscribe"`} {
			if !strings.Contains(body, want) {
				t.Errorf("New feed Reeder render missing %q", want)
			}
		}
	})

	t.Run("list pagination uses scoped links and an in-pane top target", func(t *testing.T) {
		fixture.user.EntriesPerPage = 1
		if err := fixture.store.UpdateUser(fixture.user); err != nil {
			t.Fatalf("update entries per page: %v", err)
		}
		feedID := int64String(fixture.feed.ID)
		path := "/feed/" + feedID + "/entries/all"
		page := fixture.request(t, "GET", path, map[string]string{"feedID": feedID})
		fixture.h.showFeedEntriesAllPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `aria-label="List pagination"`)
		for _, want := range []string{
			`href="` + path + `?offset=1" data-page="next" rel="next"`,
			`href="` + path + `?offset=2" data-page="last"`,
			`role="link" aria-disabled="true"`,
			`href="#reeder-list-top"`, `id="reeder-list-top"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("Reeder pagination missing %q", want)
			}
		}
	})
}

func TestNonReederLayoutRemainsLegacy(t *testing.T) {
	fixture := newReederRouteFixture(t)
	fixture.user.Theme = "system_serif"
	if err := fixture.store.UpdateUser(fixture.user); err != nil {
		t.Fatalf("update user: %v", err)
	}
	fixture.session.SetTheme("system_serif")

	page := fixture.request(t, "GET", "/unread", nil)
	fixture.h.showUnreadPage(page.recorder, page.request)
	body := page.recorder.Body.String()
	if page.recorder.Code != 200 {
		t.Fatalf("status = %d, body=%s", page.recorder.Code, body)
	}
	if !strings.Contains(body, `<header class="header">`) || !strings.Contains(body, `<main id="main">`) {
		t.Fatal("non-Reeder theme lost the legacy header/main layout")
	}
	if strings.Contains(body, `data-pane="sources"`) || strings.Contains(body, `class="rc-row`) {
		t.Fatal("non-Reeder theme rendered Reeder pane markup")
	}
	if strings.Contains(body, `style="`) {
		t.Fatal("legacy render unexpectedly gained a style attribute")
	}
}

func requireRenderedReederPage(t *testing.T, status int, body, required string) string {
	t.Helper()
	if status != 200 {
		t.Fatalf("status = %d, want 200; body=%s", status, body)
	}
	if !strings.Contains(body, required) {
		t.Fatalf("render missing %q", required)
	}
	if strings.Contains(body, `style="`) {
		t.Fatal("Reeder render contains style attribute")
	}
	return body
}

func int64String(id int64) string {
	return strconv.FormatInt(id, 10)
}
