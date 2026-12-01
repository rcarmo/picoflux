// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"miniflux.app/v2/internal/crypto"
)

func TestAPIKeyDigestLifecycle(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "api-key-digest-user")

	apiKey, err := store.CreateAPIKey(user.ID, "Mobile reader")
	if err != nil {
		t.Fatal(err)
	}
	if len(apiKey.Token) != 64 {
		t.Fatalf("raw API key length: got %d, want 64", len(apiKey.Token))
	}

	var storedHash []byte
	var storedType string
	if err := store.db.QueryRow(`SELECT token_hash, typeof(token_hash) FROM api_keys WHERE id=$1`, apiKey.ID).Scan(&storedHash, &storedType); err != nil {
		t.Fatal(err)
	}
	if storedType != "blob" || !bytes.Equal(storedHash, crypto.HashToken(apiKey.Token)) {
		t.Fatalf("stored API key is not its SHA-256 digest: type=%q", storedType)
	}

	authenticated, err := store.UserByAPIKey(apiKey.Token)
	if err != nil {
		t.Fatal(err)
	}
	if authenticated == nil || authenticated.ID != user.ID {
		t.Fatalf("raw API key did not authenticate user %d: %+v", user.ID, authenticated)
	}
	if authenticated, err = store.UserByAPIKey(hex.EncodeToString(storedHash)); err != nil || authenticated != nil {
		t.Fatalf("stored digest was accepted as a raw API key: user=%+v err=%v", authenticated, err)
	}

	apiKeys, err := store.APIKeys(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(apiKeys) != 1 || apiKeys[0].Token != "" {
		t.Fatalf("API key listing exposed a token: %+v", apiKeys)
	}

	if err := store.SetAPIKeyUsedTimestamp(user.ID, apiKey.Token); err != nil {
		t.Fatal(err)
	}
	var used bool
	if err := store.db.QueryRow(`SELECT last_used_at IS NOT NULL FROM api_keys WHERE id=$1`, apiKey.ID).Scan(&used); err != nil {
		t.Fatal(err)
	}
	if !used {
		t.Fatal("API key use timestamp was not updated")
	}

	if _, err := store.CreateAPIKey(user.ID, "mobile READER"); !errors.Is(err, ErrAPIKeyAlreadyExists) {
		t.Fatalf("case-insensitive duplicate API key description: got %v", err)
	}
	if err := store.DeleteAPIKey(user.ID, apiKey.ID); err != nil {
		t.Fatal(err)
	}
	if authenticated, err = store.UserByAPIKey(apiKey.Token); err != nil || authenticated != nil {
		t.Fatalf("deleted API key still authenticated: user=%+v err=%v", authenticated, err)
	}
}

func TestFeverTokenDigestLifecycleAndUnrelatedUpdate(t *testing.T) {
	store := newTestStore(t)
	user := createTestUser(t, store, "fever-digest-user")

	feverToken := strings.Repeat("a1", 16)
	integration, err := store.Integration(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	integration.FeverEnabled = true
	integration.FeverUsername = "fever-reader"
	integration.FeverTokenHash = crypto.HashToken(strings.ToLower(feverToken))
	if err := store.UpdateIntegration(integration); err != nil {
		t.Fatal(err)
	}

	for _, candidate := range []string{feverToken, strings.ToUpper(feverToken)} {
		authenticated, err := store.UserByFeverToken(candidate)
		if err != nil {
			t.Fatal(err)
		}
		if authenticated == nil || authenticated.ID != user.ID {
			t.Fatalf("Fever token %q did not authenticate user %d: %+v", candidate, user.ID, authenticated)
		}
	}
	if authenticated, err := store.UserByFeverToken(hex.EncodeToString(integration.FeverTokenHash)); err != nil || authenticated != nil {
		t.Fatalf("stored Fever digest was accepted as a raw token: user=%+v err=%v", authenticated, err)
	}

	integration.PinboardEnabled = true
	integration.PinboardTags = "digest-preservation"
	if err := store.UpdateIntegration(integration); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.Integration(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(reloaded.FeverTokenHash, integration.FeverTokenHash) {
		t.Fatal("unrelated integration update replaced or cleared the Fever digest")
	}
	if authenticated, err := store.UserByFeverToken(feverToken); err != nil || authenticated == nil {
		t.Fatalf("Fever token stopped authenticating after unrelated update: user=%+v err=%v", authenticated, err)
	}

	integration.FeverEnabled = false
	integration.FeverTokenHash = nil
	if err := store.UpdateIntegration(integration); err != nil {
		t.Fatal(err)
	}
	if authenticated, err := store.UserByFeverToken(feverToken); err != nil || authenticated != nil {
		t.Fatalf("disabled Fever token still authenticated: user=%+v err=%v", authenticated, err)
	}
}
