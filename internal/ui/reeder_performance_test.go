// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"miniflux.app/v2/internal/model"
)

func benchmarkReederRouteFixture(b *testing.B) *reederRouteFixture {
	b.Helper()
	fixture := newReederRouteFixture(b)
	fixture.user.EntriesPerPage = 150
	if err := fixture.store.UpdateUser(fixture.user); err != nil {
		b.Fatal(err)
	}
	fixture.session.SetUser(fixture.user)
	published := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	body := strings.Repeat("Representative Reeder route content for list excerpts and retained panes. ", 36)
	for i := len(fixture.entries); i < 180; i++ {
		entry := model.NewEntry()
		entry.Hash = fmt.Sprintf("reeder-route-%03d", i)
		entry.Title = fmt.Sprintf("Representative route story %03d", i)
		entry.URL = fmt.Sprintf("https://example.org/reeder-route-%03d", i)
		entry.Content = fmt.Sprintf("<p>%s</p><img src=\"https://example.org/hero-%03d.jpg\">", body, i)
		entry.Date = published.Add(-time.Duration(i) * time.Minute)
		if _, err := fixture.store.InsertEntryForFeed(fixture.user.ID, fixture.feed.ID, entry); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	return fixture
}

func BenchmarkReederListPaneRoute(b *testing.B) {
	fixture := benchmarkReederRouteFixture(b)
	b.ReportAllocs()
	for b.Loop() {
		page := fixture.request(b, "GET", "/unread", nil)
		page.request.Header.Set("X-Reeder-Panes", "list,article")
		fixture.h.showUnreadPage(page.recorder, page.request)
		if page.recorder.Code != 200 || strings.Count(page.recorder.Body.String(), `class="rc-row`) < 149 {
			b.Fatalf("Reeder list route: status=%d rows=%d", page.recorder.Code, strings.Count(page.recorder.Body.String(), `class="rc-row`))
		}
	}
}
