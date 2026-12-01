// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import "testing"

func TestUpdateReederPreferencesDoesNotClobberOtherFields(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "reeder-prefs")
	user.EntryDirection = "desc"
	user.MarkReadOnView = true
	user.Theme = "reeder"
	user.EntriesPerPage = 50
	if err := store.UpdateUser(user); err != nil {
		t.Fatal(err)
	}

	concurrent := user
	concurrent.EntriesPerPage = 25
	if err := store.UpdateUser(concurrent); err != nil {
		t.Fatal(err)
	}
	asc := "asc"
	if err := store.UpdateReederPreferences(user.ID, &asc, nil); err != nil {
		t.Fatal(err)
	}

	got, err := store.UserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.EntryDirection != "asc" || got.EntriesPerPage != 25 || !got.MarkReadOnView || got.Theme != "reeder" {
		t.Errorf("preferences clobbered unrelated fields: direction=%q entries=%d mark=%v theme=%q", got.EntryDirection, got.EntriesPerPage, got.MarkReadOnView, got.Theme)
	}
}
