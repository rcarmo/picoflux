// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"miniflux.app/v2/internal/http/request"
)

func TestUpdateReederPreferencesOnlyChangesRequestedFields(t *testing.T) {
	fixture := newReederRouteFixture(t)
	originalTheme := fixture.user.Theme
	originalEntries := fixture.user.EntriesPerPage
	values := "entry_direction=asc&mark_read_on_view=off"
	req := httptest.NewRequest(http.MethodPost, "/reeder/preferences", strings.NewReader(values))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, fixture.session))
	res := httptest.NewRecorder()
	fixture.h.updateReederPreferences(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", res.Code, res.Body.String())
	}
	user, err := fixture.store.UserByID(fixture.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user.EntryDirection != "asc" || user.MarkReadOnView {
		t.Errorf("preferences = direction %q mark %v", user.EntryDirection, user.MarkReadOnView)
	}
	if user.Theme != originalTheme || user.EntriesPerPage != originalEntries {
		t.Errorf("unrelated fields changed: theme %q entries %d", user.Theme, user.EntriesPerPage)
	}
}

func TestUpdateReederPreferencesRejectsInvalidValues(t *testing.T) {
	fixture := newReederRouteFixture(t)
	for _, values := range []string{"", "entry_direction=sideways", "mark_read_on_view=maybe"} {
		req := httptest.NewRequest(http.MethodPost, "/reeder/preferences", strings.NewReader(values))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, fixture.session))
		res := httptest.NewRecorder()
		fixture.h.updateReederPreferences(res, req)
		if res.Code != http.StatusBadRequest {
			t.Errorf("%q status = %d", values, res.Code)
		}
	}
}
