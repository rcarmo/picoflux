// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader // import "miniflux.app/v2/internal/googlereader"

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseStreamFilterRejectsMalformedNumericParameters(t *testing.T) {
	for _, query := range []string{"n=invalid", "n=-1", "c=invalid", "ot=-1", "nt=invalid", "r=sideways"} {
		r := httptest.NewRequest(http.MethodGet, "/reader/api/0/stream/items/ids?"+query, nil)
		if _, err := parseStreamFilterFromRequest(r); err == nil {
			t.Errorf("query %q should fail", query)
		}
	}
}

func TestMalformedStreamFilterReturnsBadRequest(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/reader/api/0/stream/items/ids?n=invalid", nil)
	w := httptest.NewRecorder()
	(&greaderHandler{}).streamItemIDsHandler(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("got status %d, want 400: %s", w.Code, w.Body)
	}
}

func TestParseStreamFilterAcceptsNonNegativeNumericParameters(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/reader/api/0/stream/items/ids?n=25&c=3&ot=4&nt=5&r=o", nil)
	got, err := parseStreamFilterFromRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 25 || got.Offset != 3 || got.StartTime != 4 || got.StopTime != 5 || got.SortDirection != "asc" {
		t.Fatalf("unexpected modifiers: %+v", got)
	}
}

func TestStreamTypeString(t *testing.T) {
	scenarios := map[StreamType]string{
		NoStream:       "NoStream",
		FeedStream:     "FeedStream",
		LikeStream:     "LikeStream",
		StreamType(42): "StreamType(42)",
		StreamType(-1): "StreamType(-1)",
	}

	for streamType, expected := range scenarios {
		if result := streamType.String(); result != expected {
			t.Errorf(`Unexpected result for stream type %d, got %q instead of %q`, int(streamType), result, expected)
		}
	}
}
