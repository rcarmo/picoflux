// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"regexp"
	"strings"
	"testing"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/ui/static"
)

func TestReederAppearanceHookIsThemeGatedAndNonced(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })

	if err := static.GenerateBinaryBundles(); err != nil {
		t.Fatalf("GenerateBinaryBundles() error: %v", err)
	}
	engine := NewEngine("")
	engine.ParseTemplates()

	render := func(theme string) string {
		return string(engine.Render("login.html", map[string]any{
			"language":        "en_US",
			"theme":           theme,
			"theme_checksum":  "css-checksum",
			"app_js_checksum": "js-checksum",
			"sw_js_checksum":  "sw-checksum",
			"webAuthnEnabled": false,
			"redirectURL":     "/unread",
			"csrf":            "csrf-token",
		}))
	}

	reeder := render("reeder")
	if !strings.Contains(reeder, `localStorage.getItem("picoflux:reeder:appearance")`) {
		t.Fatal("Reeder render is missing the per-device appearance hook")
	}
	if !strings.Contains(reeder, `meta name="apple-mobile-web-app-status-bar-style" content="default"`) {
		t.Fatal("Reeder render is missing the iOS status-bar metadata")
	}

	scriptPattern := regexp.MustCompile(`(?s)<script nonce="([^"]+)">\s*\(\(\) => \{.*?picoflux:reeder:appearance.*?</script>`)
	match := scriptPattern.FindStringSubmatch(reeder)
	if len(match) != 2 {
		t.Fatal("Reeder appearance hook script does not have a nonce")
	}
	if !strings.Contains(reeder, `script-src &#39;nonce-`+match[1]+`&#39;`) &&
		!strings.Contains(reeder, `script-src 'nonce-`+match[1]+`'`) {
		t.Fatalf("appearance hook nonce %q does not match the rendered CSP", match[1])
	}

	other := render("system_serif")
	if strings.Contains(other, "picoflux:reeder:appearance") {
		t.Fatal("non-Reeder render unexpectedly includes the Reeder appearance hook")
	}
	if strings.Contains(other, `apple-mobile-web-app-status-bar-style`) {
		t.Fatal("non-Reeder render unexpectedly includes the Reeder iOS status-bar metadata")
	}
}

func TestOfflineStatusBarMetadataIsThemeGated(t *testing.T) {
	engine := NewEngine("")
	engine.ParseTemplates()

	render := func(theme string) string {
		return string(engine.Render("offline.html", map[string]any{
			"language": "en_US",
			"theme":    theme,
		}))
	}

	if !strings.Contains(render("reeder"), `apple-mobile-web-app-status-bar-style`) {
		t.Fatal("Reeder offline page is missing iOS status-bar metadata")
	}
	if strings.Contains(render("system_serif"), `apple-mobile-web-app-status-bar-style`) {
		t.Fatal("non-Reeder offline page unexpectedly includes iOS status-bar metadata")
	}
}
