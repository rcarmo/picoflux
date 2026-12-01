// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"path/filepath"
	"testing"
	"time"

	"miniflux.app/v2/internal/database"
	"miniflux.app/v2/internal/storage"
)

func newReederUITestStore(t testing.TB) *storage.Storage {
	t.Helper()
	db, err := database.NewConnectionPool(filepath.Join(t.TempDir(), "reeder-ui.db"), 1, 1, time.Minute)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate database: %v", err)
	}
	return storage.NewStorage(db)
}
