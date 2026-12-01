// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/database"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
)

func TestLogoutRevokesPersistedSessionAndExpiresCookie(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })

	db, err := database.NewConnectionPool(filepath.Join(t.TempDir(), "logout.db"), 1, 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := storage.NewStorage(db)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "reader", Password: "test-password"})
	if err != nil {
		t.Fatal(err)
	}
	session, _ := model.NewWebSession("test", "127.0.0.1")
	session.SetUser(user)
	if err := store.CreateWebSession(session); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateWebSession(session); err != nil {
		t.Fatal(err)
	}
	if persisted, err := store.WebSessionByID(session.ID); err != nil || persisted == nil || !persisted.IsAuthenticated() {
		t.Fatalf("authenticated session precondition failed: session=%v err=%v", persisted, err)
	}

	r := httptest.NewRequest(http.MethodPost, "/logout", nil)
	ctx := context.WithValue(r.Context(), request.UserIDContextKey, user.ID)
	ctx = context.WithValue(ctx, request.WebSessionContextKey, session)
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()

	(&handler{store: store}).logout(w, r)

	if w.Code != http.StatusFound {
		t.Fatalf("got status %d, want 302: %s", w.Code, w.Body)
	}
	persisted, err := store.WebSessionByID(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted != nil {
		t.Fatal("logout left the persisted session active")
	}
	// A stale in-flight request cannot recreate a deleted row with UPDATE.
	session.SetTheme("system")
	if err := store.UpdateWebSession(session); err == nil {
		t.Fatal("stale session update unexpectedly succeeded after logout")
	}
	if persisted, err := store.WebSessionByID(session.ID); err != nil || persisted != nil {
		t.Fatalf("stale session update recreated a revoked session: session=%v err=%v", persisted, err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || cookies[0].MaxAge >= 0 {
		t.Fatalf("expected an expired session cookie, got %+v", cookies)
	}
	if cookies[0].Value != "" {
		t.Fatal("expired logout cookie unexpectedly contained a session value")
	}

	// A storage outage must not report a successful logout or expire the cookie.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	(&handler{store: store}).logout(w, r)
	if w.Code != http.StatusInternalServerError || len(w.Result().Cookies()) != 0 {
		t.Fatalf("logout hid a failed revocation: status=%d, cookies=%v", w.Code, w.Result().Cookies())
	}
}
