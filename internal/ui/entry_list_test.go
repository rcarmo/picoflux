// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"strings"
	"testing"

	"miniflux.app/v2/internal/model"
)

func TestWithListContentIsThemeGated(t *testing.T) {
	store := newReederUITestStore(t)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "list-content", Password: "password"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	category, err := store.FirstCategory(user.ID)
	if err != nil {
		t.Fatalf("first category: %v", err)
	}
	feed := &model.Feed{UserID: user.ID, Category: category, Title: "Feed", FeedURL: "https://example.org/list-content", SiteURL: "https://example.org"}
	if err := store.CreateFeed(feed); err != nil {
		t.Fatalf("create feed: %v", err)
	}
	entry := model.NewEntry()
	entry.Hash = "list-content"
	entry.Title = "List content"
	entry.URL = "https://example.org/entry"
	entry.Content = strings.Repeat("x", reederContentPrefixLength+500)
	if _, err := store.InsertEntryForFeed(user.ID, feed.ID, entry); err != nil {
		t.Fatalf("insert entry: %v", err)
	}

	for _, test := range []struct {
		name    string
		theme   string
		wantLen int
	}{
		{"reeder uses prefix", "reeder", reederContentPrefixLength},
		{"other theme excludes content", "system_serif", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			user.Theme = test.theme
			entries, err := withListContent(store.NewEntryQueryBuilder(user.ID).WithEntryIDs(entry.ID), user).GetEntries()
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if len(entries) != 1 {
				t.Fatalf("entries = %d, want 1", len(entries))
			}
			if len([]rune(entries[0].Content)) != test.wantLen {
				t.Errorf("content length = %d, want %d", len([]rune(entries[0].Content)), test.wantLen)
			}
		})
	}
}
