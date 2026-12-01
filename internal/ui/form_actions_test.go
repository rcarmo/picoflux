// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"testing"

	"miniflux.app/v2/internal/config"
)

func TestValidLocalRedirect(t *testing.T) {
	previous := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previous })

	for _, target := range []string{"/unread", "/feed/1/entries?offset=50"} {
		if !validLocalRedirect(target) {
			t.Errorf("valid local redirect %q rejected", target)
		}
	}
	for _, target := range []string{"", "https://evil.example", "//evil.example", "unread", "/\\evil.example"} {
		if validLocalRedirect(target) {
			t.Errorf("unsafe redirect %q accepted", target)
		}
	}
}
