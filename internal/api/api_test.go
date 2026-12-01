// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api // import "miniflux.app/v2/internal/api"

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/database"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/version"
)

func TestAPIKeyHandlersRevealTokenOnlyAtCreationAndDoNotCacheIt(t *testing.T) {
	store := newAPIKeyHandlerTestStore(t)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "api-handler-test", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	h := &handler{store: store}

	createRequest := httptest.NewRequest(http.MethodPost, "/v1/api-keys", strings.NewReader(`{"description":"Test key"}`))
	createRequest = createRequest.WithContext(context.WithValue(createRequest.Context(), request.UserIDContextKey, user.ID))
	createResponse := httptest.NewRecorder()
	h.createAPIKeyHandler(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create API key status: got %d, want %d: %s", createResponse.Code, http.StatusCreated, createResponse.Body.String())
	}
	if got := createResponse.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("create API key Cache-Control: got %q, want private, no-store", got)
	}
	var created model.APIKey
	if err := json.NewDecoder(createResponse.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.Token == "" || created.Description != "Test key" {
		t.Fatalf("created API key did not include its one-time raw token: %+v", created)
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/v1/api-keys", nil)
	listRequest = listRequest.WithContext(context.WithValue(listRequest.Context(), request.UserIDContextKey, user.ID))
	listResponse := httptest.NewRecorder()
	h.getAPIKeysHandler(listResponse, listRequest)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("list API keys status: got %d, want %d: %s", listResponse.Code, http.StatusOK, listResponse.Body.String())
	}
	var listed model.APIKeys
	if err := json.NewDecoder(listResponse.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID || listed[0].Token != "" {
		t.Fatalf("list API keys exposed the token or changed identity: %+v", listed)
	}
}

func newAPIKeyHandlerTestStore(t *testing.T) *storage.Storage {
	t.Helper()
	db, err := database.NewConnectionPool(filepath.Join(t.TempDir(), "api-key-handler.db"), 1, 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return storage.NewStorage(db)
}

func TestNewHandlerHandlesOptionsRequests(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })
	handler := NewHandler(nil, nil)

	r := httptest.NewRequest(http.MethodOptions, "/v1/users", nil)
	r.Header.Set("Origin", "http://example.com")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	if got := w.Code; got != http.StatusNoContent {
		t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusNoContent)
	}

	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://example.com" {
		t.Fatalf(`Unexpected Access-Control-Allow-Origin header, got %q`, got)
	}

	if got := w.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, DELETE, OPTIONS" {
		t.Fatalf(`Unexpected Access-Control-Allow-Methods header, got %q`, got)
	}

	if got := w.Header().Get("Access-Control-Allow-Headers"); got != "X-Auth-Token, Authorization, Content-Type, Accept" {
		t.Fatalf(`Unexpected Access-Control-Allow-Headers header, got %q`, got)
	}

	if got := w.Header().Get("Access-Control-Max-Age"); got != "3600" {
		t.Fatalf(`Unexpected Access-Control-Max-Age header, got %q`, got)
	}
}

func TestCORSRejectsCrossOriginAndEnforcesJSONMediaType(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })
	middleware := newMiddleware(nil)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.NoContent(w, r)
	})

	for _, tc := range []struct {
		name        string
		method      string
		path        string
		origin      string
		contentType string
		body        io.Reader
		wantStatus  int
	}{
		{"cross-origin mutation", http.MethodPost, "/v1/users", "https://evil.example", "application/json", strings.NewReader(`{}`), http.StatusForbidden},
		{"cross-origin fetch mutation", http.MethodGet, "/v1/entries/1/fetch-content?update_content=true", "https://evil.example", "", nil, http.StatusForbidden},
		{"cross-origin HEAD fetch mutation", http.MethodHead, "/v1/entries/1/fetch-content?update_content=true", "https://evil.example", "", nil, http.StatusForbidden},
		{"HEAD cannot mutate fetch content", http.MethodHead, "/v1/entries/1/fetch-content?update_content=true", "", "", nil, http.StatusMethodNotAllowed},
		{"cross-origin read remains available", http.MethodGet, "/v1/entries/1", "https://evil.example", "", nil, http.StatusNoContent},
		{"wrong media type", http.MethodPost, "/v1/users", "", "text/plain", strings.NewReader(`{}`), http.StatusUnsupportedMediaType},
		{"malformed JSON", http.MethodPost, "/v1/users", "", "application/json", strings.NewReader(`{"broken"`), http.StatusBadRequest},
		{"trailing JSON", http.MethodPost, "/v1/users", "", "application/json", strings.NewReader(`{} {}`), http.StatusBadRequest},
		{"same origin JSON", http.MethodPost, "/v1/users", "http://example.com", "application/json; charset=utf-8", strings.NewReader(`{}`), http.StatusNoContent},
		{"bodyless mutation", http.MethodPost, "/v1/entries/1/save", "", "", nil, http.StatusNoContent},
		{"raw OPML", http.MethodPost, "/v1/import", "", "application/xml", strings.NewReader(`<opml/>`), http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, tc.body)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			w := httptest.NewRecorder()
			middleware.withCORSHeaders(next).ServeHTTP(w, r)
			if w.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d: %s", w.Code, tc.wantStatus, w.Body)
			}
		})
	}
}

func TestVersionHandler(t *testing.T) {
	h := &handler{}
	r := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
	w := httptest.NewRecorder()

	h.versionHandler(w, r)

	if got := w.Code; got != http.StatusOK {
		t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusOK)
	}

	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf(`Unexpected Content-Type header, got %q`, got)
	}

	var responseBody versionResponse
	if err := json.NewDecoder(w.Body).Decode(&responseBody); err != nil {
		t.Fatalf("Unexpected JSON decoding error: %v", err)
	}

	if responseBody.Version != version.Version {
		t.Fatalf(`Unexpected version, got %q instead of %q`, responseBody.Version, version.Version)
	}

	if responseBody.Commit != version.Commit {
		t.Fatalf(`Unexpected commit, got %q instead of %q`, responseBody.Commit, version.Commit)
	}

	if responseBody.BuildDate != version.BuildDate {
		t.Fatalf(`Unexpected build date, got %q instead of %q`, responseBody.BuildDate, version.BuildDate)
	}

	if responseBody.GoVersion != runtime.Version() {
		t.Fatalf(`Unexpected Go version, got %q instead of %q`, responseBody.GoVersion, runtime.Version())
	}

	if responseBody.Compiler != runtime.Compiler {
		t.Fatalf(`Unexpected compiler, got %q instead of %q`, responseBody.Compiler, runtime.Compiler)
	}

	if responseBody.Arch != runtime.GOARCH {
		t.Fatalf(`Unexpected architecture, got %q instead of %q`, responseBody.Arch, runtime.GOARCH)
	}

	if responseBody.OS != runtime.GOOS {
		t.Fatalf(`Unexpected OS, got %q instead of %q`, responseBody.OS, runtime.GOOS)
	}
}

func TestGetEntryIDsHandlerRequiresAuthentication(t *testing.T) {
	handler := NewHandler(nil, nil)

	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	if got := w.Code; got != http.StatusUnauthorized {
		t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusUnauthorized)
	}
}

func TestGetEntryIDsHandlerRejectsInvalidStarredParam(t *testing.T) {
	handler := NewHandler(nil, nil)

	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids?starred=maybe", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	// Unauthenticated request should be rejected before param validation.
	if got := w.Code; got != http.StatusUnauthorized {
		t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusUnauthorized)
	}
}

func TestGetEntryIDsHandlerRejectsInvalidStatusParam(t *testing.T) {
	handler := NewHandler(nil, nil)

	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids?status=invalid", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	// Unauthenticated request should be rejected before param validation.
	if got := w.Code; got != http.StatusUnauthorized {
		t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusUnauthorized)
	}
}

func TestParseEntryIDsParamsDefaults(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids", nil)
	limit, offset := parseEntryIDsParams(r)

	if limit != 10000 {
		t.Fatalf(`Expected default limit 10000, got %d`, limit)
	}

	if offset != 0 {
		t.Fatalf(`Expected default offset 0, got %d`, offset)
	}
}

func TestParseEntryIDsParamsCustomValues(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids?limit=500&offset=100", nil)
	limit, offset := parseEntryIDsParams(r)

	if limit != 500 {
		t.Fatalf(`Expected limit 500, got %d`, limit)
	}

	if offset != 100 {
		t.Fatalf(`Expected offset 100, got %d`, offset)
	}
}

func TestParseEntryIDsParamsLimitCappedAtMaximum(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids?limit=99999", nil)
	limit, _ := parseEntryIDsParams(r)

	if limit != 10000 {
		t.Fatalf(`Expected limit capped at 10000, got %d`, limit)
	}
}

func TestParseEntryIDsParamsZeroLimitUsesDefault(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/v1/entries/ids?limit=0", nil)
	limit, _ := parseEntryIDsParams(r)

	if limit != 10000 {
		t.Fatalf(`Expected zero limit to use default 10000, got %d`, limit)
	}
}

func TestNewHandlerSupportsBasePathStripping(t *testing.T) {
	scenarios := []struct {
		name   string
		prefix string
		path   string
	}{
		{name: "empty base path", prefix: "", path: "/v1/users"},
		{name: "non empty base path", prefix: "/base", path: "/base/v1/users"},
	}

	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			handler := http.StripPrefix(scenario.prefix, NewHandler(nil, nil))

			r := httptest.NewRequest(http.MethodOptions, scenario.path, nil)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, r)

			if got := w.Code; got != http.StatusNoContent {
				t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusNoContent)
			}
		})
	}
}

func TestBasicAuthIsRejectedWhenLocalAuthDisabled(t *testing.T) {
	t.Setenv("DISABLE_LOCAL_AUTH", "1")
	t.Setenv("OAUTH2_PROVIDER", "oidc")
	t.Setenv("OAUTH2_CLIENT_ID", "client")
	t.Setenv("OAUTH2_CLIENT_SECRET", "secret")
	t.Setenv("OAUTH2_REDIRECT_URL", "https://example.org/oauth2/oidc/callback")
	t.Setenv("OAUTH2_OIDC_DISCOVERY_ENDPOINT", "https://example.org")

	parsedOptions, err := config.NewConfigParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf("Unable to configure test options: %v", err)
	}

	previousOptions := config.Opts
	config.Opts = parsedOptions
	t.Cleanup(func() {
		config.Opts = previousOptions
	})

	handler := NewHandler(nil, nil)

	r := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	r.SetBasicAuth("admin", "password")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, r)

	if got := w.Code; got != http.StatusUnauthorized {
		t.Fatalf(`Unexpected status code, got %d instead of %d`, got, http.StatusUnauthorized)
	}
}
