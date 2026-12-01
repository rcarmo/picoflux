// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

import "testing"

func TestThemesIncludesReederClassic(t *testing.T) {
	if got := Themes()["reeder"]; got != "Reeder Classic" {
		t.Fatalf("Themes()[reeder] = %q, want %q", got, "Reeder Classic")
	}
}

func TestThemeColorReeder(t *testing.T) {
	for _, tc := range []struct {
		scheme string
		want   string
	}{
		{scheme: "light", want: "#f7f6f4"},
		{scheme: "dark", want: "#1e1e1e"},
	} {
		t.Run(tc.scheme, func(t *testing.T) {
			if got := ThemeColor("reeder", tc.scheme); got != tc.want {
				t.Fatalf("ThemeColor(reeder, %q) = %q, want %q", tc.scheme, got, tc.want)
			}
		})
	}
}
