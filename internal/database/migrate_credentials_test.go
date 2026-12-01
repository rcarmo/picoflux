// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package database

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"

	"miniflux.app/v2/internal/crypto"
)

func TestMigrateCredentialDigestsPreservesKeysAndReconcilesDescriptions(t *testing.T) {
	db := openMigrationTestDB(t)
	applyTestMigrations(t, db, 6)

	if _, err := db.Exec(`
		INSERT INTO users (id, username) VALUES (1, 'alice'), (2, 'bob');
		INSERT INTO integrations (user_id, fever_enabled, fever_username, fever_token)
		VALUES (1, 1, 'alice', 'ABCDEF0123456789ABCDEF0123456789');
		INSERT INTO integrations (user_id) VALUES (2);
		INSERT INTO api_keys (id, user_id, token, description, last_used_at, created_at)
		VALUES
			(7, 1, 'raw-api-key-seven', 'Mobile', '2025-01-02 03:04:05', '2024-01-02 03:04:05'),
			(8, 1, 'raw-api-key-eight', 'mobile', NULL, '2024-02-03 04:05:06'),
			(9, 1, 'raw-api-key-nine', 'mobile (duplicate key 8)', NULL, '2024-03-04 05:06:07'),
			(10, 2, 'raw-api-key-ten', 'mobile', NULL, '2024-04-05 06:07:08'),
			(11, 1, 'raw-api-key-eleven', 'Écho', NULL, '2024-05-06 07:08:09'),
			(12, 1, 'raw-api-key-twelve', 'écho', NULL, '2024-06-07 08:09:10'),
			(99, 1, 'deleted-api-key', 'Deleted', NULL, '2024-07-08 09:10:11');
		DELETE FROM api_keys WHERE id=99;
	`); err != nil {
		t.Fatal(err)
	}

	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	assertSchemaVersion(t, db, schemaVersion)

	assertNoColumn(t, db, "api_keys", "token")
	assertNoColumn(t, db, "integrations", "fever_token")
	assertColumn(t, db, "api_keys", "token_hash", "BLOB", true, "")
	assertColumn(t, db, "integrations", "fever_token_hash", "BLOB", false, "")

	rows, err := db.Query(`
		SELECT id, user_id, token_hash, description, last_used_at, created_at
		FROM api_keys
		ORDER BY id
	`)
	if err != nil {
		t.Fatal(err)
	}

	type migratedKey struct {
		id          int64
		userID      int64
		hash        []byte
		description string
		lastUsedAt  sql.NullTime
		createdAt   sql.NullTime
	}
	var got []migratedKey
	for rows.Next() {
		var key migratedKey
		if err := rows.Scan(&key.id, &key.userID, &key.hash, &key.description, &key.lastUsedAt, &key.createdAt); err != nil {
			t.Fatal(err)
		}
		got = append(got, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("API key count: got %d, want 6", len(got))
	}
	if got[0].id != 7 || got[1].id != 8 || got[2].id != 9 || got[3].id != 10 || got[4].id != 11 || got[5].id != 12 {
		t.Fatalf("API key IDs were not preserved: %+v", got)
	}
	for i, raw := range []string{"raw-api-key-seven", "raw-api-key-eight", "raw-api-key-nine", "raw-api-key-ten", "raw-api-key-eleven", "raw-api-key-twelve"} {
		if !bytes.Equal(got[i].hash, crypto.HashToken(raw)) {
			t.Fatalf("API key %d digest does not authenticate its original token", got[i].id)
		}
	}
	if got[0].description != "Mobile" {
		t.Fatalf("first duplicate description changed: %q", got[0].description)
	}
	if got[1].description != "mobile (duplicate key 8)-2" {
		t.Fatalf("unexpected deterministic reconciliation: %q", got[1].description)
	}
	if got[2].description != "mobile (duplicate key 8)" {
		t.Fatalf("reserved original description changed: %q", got[2].description)
	}
	if got[3].description != "mobile" {
		t.Fatalf("same description for another user changed: %q", got[3].description)
	}
	if got[4].description != "Écho" || got[5].description != "écho" {
		t.Fatalf("SQLite-incompatible non-ASCII case folding changed descriptions: %q, %q", got[4].description, got[5].description)
	}
	if !got[0].lastUsedAt.Valid || !got[0].createdAt.Valid {
		t.Fatal("API key timestamps were not preserved")
	}

	var feverHash []byte
	if err := db.QueryRow(`SELECT fever_token_hash FROM integrations WHERE user_id=1`).Scan(&feverHash); err != nil {
		t.Fatal(err)
	}
	wantFeverHash := crypto.HashToken("abcdef0123456789abcdef0123456789")
	if !bytes.Equal(feverHash, wantFeverHash) {
		t.Fatal("existing uppercase Fever key was not migrated as a lowercase digest")
	}

	var sequence int64
	if err := db.QueryRow(`SELECT seq FROM sqlite_sequence WHERE name='api_keys'`).Scan(&sequence); err != nil {
		t.Fatal(err)
	}
	if sequence != 99 {
		t.Fatalf("API key AUTOINCREMENT high-water mark: got %d, want 99", sequence)
	}
	var nextID int64
	if err := db.QueryRow(`INSERT INTO api_keys (user_id, token_hash, description) VALUES (1, $1, 'New key') RETURNING id`, crypto.HashToken("new-key")).Scan(&nextID); err != nil {
		t.Fatal(err)
	}
	if nextID != 100 {
		t.Fatalf("API key ID was reused after migration: got %d, want 100", nextID)
	}

	if _, err := db.Exec(`INSERT INTO api_keys (user_id, token_hash, description) VALUES (1, $1, 'MOBILE')`, crypto.HashToken("race-token")); err == nil {
		t.Fatal("case-insensitive API key description uniqueness is not enforced")
	}
	if _, err := db.Exec(`INSERT INTO api_keys (user_id, token_hash, description) VALUES (2, $1, 'MOBILE')`, crypto.HashToken("other-race-token")); err == nil {
		t.Fatal("expected duplicate for the second user to be rejected case-insensitively")
	}
}

func assertNoColumn(t *testing.T, db *sql.DB, table, unwanted string) {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			t.Fatal(err)
		}
		if strings.EqualFold(name, unwanted) {
			t.Fatalf("legacy plaintext column %s.%s still exists", table, unwanted)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
