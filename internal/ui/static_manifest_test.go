// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/ui/static"
)

func TestWebManifestResponseColors(t *testing.T) {
	if err := static.GenerateBinaryBundles(); err != nil {
		t.Fatalf("GenerateBinaryBundles() error: %v", err)
	}

	tests := []struct {
		name             string
		theme            string
		wantBackground   string
		wantTheme        string
		wantThemePresent bool
	}{
		{
			name:             "reeder",
			theme:            "reeder",
			wantBackground:   "#f7f6f4",
			wantTheme:        "#f7f6f4",
			wantThemePresent: true,
		},
		{
			name:             "existing theme remains unchanged",
			theme:            "system_serif",
			wantBackground:   "#fff",
			wantThemePresent: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			session := &model.WebSession{}
			session.SetTheme(test.theme)
			req := httptest.NewRequest(http.MethodGet, "/manifest.json", nil)
			req = req.WithContext(context.WithValue(req.Context(), request.WebSessionContextKey, session))
			res := httptest.NewRecorder()

			(&handler{}).showWebManifest(res, req)

			if res.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; body: %s", res.Code, http.StatusOK, res.Body.String())
			}
			var manifest map[string]any
			if err := json.Unmarshal(res.Body.Bytes(), &manifest); err != nil {
				t.Fatalf("manifest response is not JSON: %v", err)
			}
			if got := manifest["background_color"]; got != test.wantBackground {
				t.Errorf("background_color = %v, want %q", got, test.wantBackground)
			}
			gotTheme, present := manifest["theme_color"]
			if present != test.wantThemePresent {
				t.Errorf("theme_color presence = %v, want %v; manifest: %s", present, test.wantThemePresent, res.Body.String())
			}
			if present && gotTheme != test.wantTheme {
				t.Errorf("theme_color = %v, want %q", gotTheme, test.wantTheme)
			}
		})
	}
}
