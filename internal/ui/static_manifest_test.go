// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import "testing"

func TestWebManifestColorsForReeder(t *testing.T) {
	background, theme := webManifestColors("reeder")
	if background != "#f7f6f4" {
		t.Errorf("background color = %q, want %q", background, "#f7f6f4")
	}
	if theme != "#f7f6f4" {
		t.Errorf("theme color = %q, want %q", theme, "#f7f6f4")
	}
}
