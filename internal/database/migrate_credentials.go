// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package database // import "miniflux.app/v2/internal/database"

import (
	"database/sql"
	"fmt"
	"strings"

	"miniflux.app/v2/internal/crypto"
)

// migrateCredentialDigests removes reusable plaintext tokens from api_keys and
// integrations while preserving every existing key's identity and validity.
//
// Replaced pages, backups, and SQLite WAL files can still contain recoverable
// plaintext credentials and must be handled under the operator's retention
// policy. Users should rotate credentials if an old copy may have been exposed.
func migrateCredentialDigests(tx *sql.Tx) error {
	if err := migrateAPIKeyDigests(tx); err != nil {
		return err
	}
	if err := migrateFeverTokenDigests(tx); err != nil {
		return err
	}
	return nil
}

type legacyAPIKeyRow struct {
	id          int64
	userID      int64
	token       string
	description string
	lastUsedAt  any
	createdAt   any
}

func migrateAPIKeyDigests(tx *sql.Tx) error {
	var previousSequence int64
	if err := tx.QueryRow(`SELECT seq FROM sqlite_sequence WHERE name='api_keys'`).Scan(&previousSequence); err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("read API key ID sequence: %w", err)
	}

	rows, err := tx.Query(`
		SELECT id, user_id, token, description, last_used_at, created_at
		FROM api_keys
		ORDER BY user_id, id
	`)
	if err != nil {
		return fmt.Errorf("read legacy API keys: %w", err)
	}

	var legacyRows []legacyAPIKeyRow
	for rows.Next() {
		var row legacyAPIKeyRow
		if err := rows.Scan(&row.id, &row.userID, &row.token, &row.description, &row.lastUsedAt, &row.createdAt); err != nil {
			rows.Close()
			return fmt.Errorf("scan legacy API key: %w", err)
		}
		legacyRows = append(legacyRows, row)
		if row.id > previousSequence {
			previousSequence = row.id
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close legacy API keys: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate legacy API keys: %w", err)
	}

	normalizeDescriptions(legacyRows)

	if _, err := tx.Exec(`
		CREATE TABLE api_keys_migrated (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			token_hash BLOB NOT NULL,
			description TEXT NOT NULL,
			last_used_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
		);
	`); err != nil {
		return fmt.Errorf("create digest API key table: %w", err)
	}

	for _, row := range legacyRows {
		if _, err := tx.Exec(`
			INSERT INTO api_keys_migrated
				(id, user_id, token_hash, description, last_used_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, row.id, row.userID, crypto.HashToken(row.token), row.description, row.lastUsedAt, row.createdAt); err != nil {
			return fmt.Errorf("copy API key %d: %w", row.id, err)
		}
	}

	if _, err := tx.Exec(`
		DROP TABLE api_keys;
		ALTER TABLE api_keys_migrated RENAME TO api_keys;
		CREATE UNIQUE INDEX api_keys_token_hash_idx ON api_keys (token_hash);
		CREATE UNIQUE INDEX api_keys_user_description_idx ON api_keys (user_id, lower(description));
	`); err != nil {
		return fmt.Errorf("install digest API key table: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM sqlite_sequence WHERE name='api_keys'`); err != nil {
		return fmt.Errorf("reset API key ID sequence: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO sqlite_sequence (name, seq) VALUES ('api_keys', $1)`, previousSequence); err != nil {
		return fmt.Errorf("restore API key ID sequence: %w", err)
	}
	return nil
}

// normalizeDescriptions keeps the lowest-ID row unchanged in each
// case-insensitive duplicate group. Other rows get a deterministic suffix that
// cannot collide with any original description; the index below then closes the
// concurrent-create race which the previous read-before-write check allowed.
func normalizeDescriptions(rows []legacyAPIKeyRow) {
	reserved := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		reserved[descriptionKey(row.userID, row.description)] = struct{}{}
	}

	used := make(map[string]struct{}, len(rows))
	for i := range rows {
		row := &rows[i]
		key := descriptionKey(row.userID, row.description)
		if _, duplicate := used[key]; !duplicate {
			used[key] = struct{}{}
			continue
		}

		base := fmt.Sprintf("%s (duplicate key %d)", row.description, row.id)
		candidate := base
		for suffix := 2; ; suffix++ {
			candidateKey := descriptionKey(row.userID, candidate)
			_, reservedCollision := reserved[candidateKey]
			_, assignedCollision := used[candidateKey]
			if !reservedCollision && !assignedCollision {
				break
			}
			candidate = fmt.Sprintf("%s-%d", base, suffix)
		}
		row.description = candidate
		used[descriptionKey(row.userID, candidate)] = struct{}{}
	}
}

func descriptionKey(userID int64, description string) string {
	return fmt.Sprintf("%d\x00%s", userID, sqliteASCIILower(description))
}

// SQLite's built-in lower() folds ASCII A-Z and leaves non-ASCII bytes alone.
func sqliteASCIILower(value string) string {
	folded := []byte(value)
	for i, b := range folded {
		if b >= 'A' && b <= 'Z' {
			folded[i] = b + ('a' - 'A')
		}
	}
	return string(folded)
}

func migrateFeverTokenDigests(tx *sql.Tx) error {
	if _, err := tx.Exec(`ALTER TABLE integrations ADD COLUMN fever_token_hash BLOB`); err != nil {
		return fmt.Errorf("add Fever token digest column: %w", err)
	}

	rows, err := tx.Query(`SELECT user_id, fever_token FROM integrations WHERE fever_token <> ''`)
	if err != nil {
		return fmt.Errorf("read legacy Fever tokens: %w", err)
	}
	type legacyFeverToken struct {
		userID int64
		token  string
	}
	var legacyTokens []legacyFeverToken
	for rows.Next() {
		var token legacyFeverToken
		if err := rows.Scan(&token.userID, &token.token); err != nil {
			rows.Close()
			return fmt.Errorf("scan legacy Fever token: %w", err)
		}
		legacyTokens = append(legacyTokens, token)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close legacy Fever tokens: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate legacy Fever tokens: %w", err)
	}

	for _, token := range legacyTokens {
		if _, err := tx.Exec(`UPDATE integrations SET fever_token_hash=$1 WHERE user_id=$2`, crypto.HashToken(strings.ToLower(token.token)), token.userID); err != nil {
			return fmt.Errorf("hash Fever token for user %d: %w", token.userID, err)
		}
	}

	if _, err := tx.Exec(`
		DROP INDEX IF EXISTS integrations_fever_token_idx;
		ALTER TABLE integrations DROP COLUMN fever_token;
		CREATE INDEX integrations_fever_token_hash_idx
			ON integrations (fever_token_hash) WHERE fever_enabled=1;
	`); err != nil {
		return fmt.Errorf("install Fever token digest column: %w", err)
	}
	return nil
}
