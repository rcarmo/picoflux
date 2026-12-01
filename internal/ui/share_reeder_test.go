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
	"miniflux.app/v2/internal/model"
)

func TestSharedEntryRenderIsSessionIndependent(t *testing.T) {
	fixture := newReederRouteFixture(t)
	entry := fixture.entries[0]
	shareCode, err := fixture.store.EntryShareCode(fixture.user.ID, entry.ID)
	if err != nil {
		t.Fatalf("create share code: %v", err)
	}

	var cacheControl, etag string
	for _, signedIn := range []bool{false, true} {
		name := "anonymous"
		var req *http.Request
		if signedIn {
			name = "signed-in-reeder"
			req = fixture.request(t, http.MethodGet, "/share/"+shareCode, map[string]string{"shareCode": shareCode}).request
		} else {
			req = httptest.NewRequest(http.MethodGet, "/share/"+shareCode, nil)
			req.SetPathValue("shareCode", shareCode)
			req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, &model.WebSession{}))
		}
		res := httptest.NewRecorder()
		var panicValue any
		func() {
			defer func() { panicValue = recover() }()
			fixture.h.sharedEntry(res, req)
		}()
		if panicValue != nil {
			t.Fatalf("%s render panicked: %v", name, panicValue)
		}
		if res.Code != http.StatusOK {
			t.Fatalf("%s status = %d; body=%s", name, res.Code, res.Body.String())
		}
		body := res.Body.String()
		for _, forbidden := range []string{`data-pane="`, `class="rc`, `data-csrf-token=`, `data-reeder-`} {
			if strings.Contains(body, forbidden) {
				t.Errorf("%s public response leaked session/Reeder markup %q", name, forbidden)
			}
		}
		if !strings.Contains(body, entry.Title) || !strings.Contains(body, `class="entry-content`) {
			t.Errorf("%s public article missing: %s", name, body)
		}
		if signedIn {
			if got := res.Header().Get("Cache-Control"); got != cacheControl {
				t.Errorf("signed-in Cache-Control = %q, anonymous %q", got, cacheControl)
			}
			if got := res.Header().Get("ETag"); got != etag {
				t.Errorf("signed-in ETag = %q, anonymous %q", got, etag)
			}
		} else {
			cacheControl = res.Header().Get("Cache-Control")
			etag = res.Header().Get("ETag")
			if cacheControl != "public, max-age=259200, immutable" {
				t.Errorf("Cache-Control = %q", cacheControl)
			}
			if etag == "" {
				t.Error("anonymous response has empty ETag")
			}
		}
	}

}
