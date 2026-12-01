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

	t.Run("settings in article pane", func(t *testing.T) {
		page := fixture.request(t, "GET", "/settings", nil)
		fixture.h.showSettingsPage(page.recorder, page.request)
		body := requireRenderedReederPage(t, page.recorder.Code, page.recorder.Body.String(), `class="rc-pane-content rc-main"`)
		for _, want := range []string{`id="form-theme"`, `data-pane="sources"`, `action="/settings"`} {
			if !strings.Contains(body, want) {
				t.Errorf("settings Reeder render missing %q", want)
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
