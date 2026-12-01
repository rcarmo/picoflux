// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package static

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestReederStylesheetBundle(t *testing.T) {
	if err := GenerateStylesheetsBundles(); err != nil {
		t.Fatalf("GenerateStylesheetsBundles() error: %v", err)
	}

	bundle, ok := StylesheetBundles["reeder.css"]
	if !ok {
		t.Fatal("StylesheetBundles does not contain reeder.css")
	}
	if len(bundle.Data) == 0 {
		t.Fatal("reeder.css bundle is empty")
	}
	if bundle.Checksum == "" {
		t.Fatal("reeder.css bundle has no checksum")
	}
	for _, token := range [][]byte{
		[]byte("--rc-bg:#f7f6f4"),
		[]byte("data-appearance=dark"),
		[]byte("data-appearance=black"),
		[]byte("prefers-color-scheme:dark"),
		[]byte(".entry-content"),
		[]byte("fieldset"),
		[]byte("dialog"),
		[]byte("--rc-meta-foreground:#575553"),
		[]byte("--rc-button-background:#b5443f"),
		[]byte("--rc-interaction:#a9413d"),
		[]byte("--rc-meta-foreground:#bcbcbc"),
		[]byte("--rc-read-title:#adadad"),
		[]byte("--rc-button-background:#a9413d"),
		[]byte("--rc-interaction:#ff9b93"),
		[]byte("--rc-focus-ring:#ff9b93"),
		[]byte(".item-status-read .item-title a{color:var(--rc-read-title)"),
		[]byte(".item-meta .item-meta-icons li :is(a,button):is(:focus,:focus-visible){color:var(--rc-interaction)"),
		[]byte(".entry-content a:hover{color:var(--rc-interaction)"),
		[]byte(".entry header h1 a:focus-visible,.entry header h1 a:hover{color:var(--rc-interaction)"),
		[]byte("html a,html a:hover,html a:focus,html .icon{color:#000}"),
		[]byte(".item-meta-icons .icon-label{position:absolute"),
		[]byte("clip-path:inset(50%)"),
		[]byte("input[type=text]:focus-visible"),
		[]byte(".skip-to-content-link:focus{z-index:20}"),
		[]byte(".toast-animate{animation:rc-toast-hold 2s"),
	} {
		if !bytes.Contains(bundle.Data, token) {
			t.Errorf("reeder.css bundle is missing %q", token)
		}
	}
	if bytes.Contains(bundle.Data, []byte(".item-meta-icons .icon-label{display:none")) {
		t.Error("mobile Reeder styles hide action labels from the accessibility tree")
	}
	if bytes.Contains(bundle.Data, []byte("/* Reeder Classic theme")) {
		t.Error("reeder.css bundle still contains its source comment; minification did not run")
	}
}

func TestReederFunctionalTextContrast(t *testing.T) {
	tests := []struct {
		name       string
		foreground string
		background string
	}{
		{"light metadata on page", "#575553", "#f7f6f4"},
		{"light metadata on pill", "#575553", "#e4e3e1"},
		{"light metadata on selected row", "#575553", "#dedddb"},
		{"light read title", "#575553", "#dedddb"},
		{"light form help", "#575553", "#fbfaf9"},
		{"light button label", "#ffffff", "#b5443f"},
		{"dark metadata on page", "#bcbcbc", "#1e1e1e"},
		{"dark metadata on pill", "#bcbcbc", "#3a3a3a"},
		{"dark metadata on selected row", "#bcbcbc", "#343434"},
		{"dark read title", "#adadad", "#343434"},
		{"dark form help", "#bcbcbc", "#2a2a2a"},
		{"dark button label", "#ffffff", "#a9413d"},
		{"black metadata on page", "#bcbcbc", "#000000"},
		{"black metadata on pill", "#bcbcbc", "#2c2c2c"},
		{"black metadata on selected row", "#bcbcbc", "#262626"},
		{"black read title", "#adadad", "#262626"},
		{"black form help", "#bcbcbc", "#1c1c1c"},
		{"black button label", "#ffffff", "#a9413d"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if ratio := contrastRatio(test.foreground, test.background); ratio < 4.5 {
				t.Errorf("contrast %s on %s = %.2f:1, want at least 4.5:1", test.foreground, test.background, ratio)
			}
		})
	}
}

func TestReederInteractionContrast(t *testing.T) {
	tests := []struct {
		name       string
		foreground string
		background string
		minimum    float64
	}{
		{"light focus ring on sheet", "#a9413d", "#fbfaf9", 3},
		{"light article link hover", "#a9413d", "#f7f6f4", 4.5},
		{"light focused action on pill", "#a9413d", "#e4e3e1", 4.5},
		{"dark focus ring on sheet", "#ff9b93", "#2a2a2a", 3},
		{"dark article link hover", "#ff9b93", "#1e1e1e", 4.5},
		{"dark focused action on pill", "#ff9b93", "#3a3a3a", 4.5},
		{"black focus ring on sheet", "#ff9b93", "#1c1c1c", 3},
		{"black article link hover", "#ff9b93", "#000000", 4.5},
		{"black focused action on selected row", "#ff9b93", "#262626", 4.5},
		{"print links", "#000000", "#ffffff", 4.5},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if ratio := contrastRatio(test.foreground, test.background); ratio < test.minimum {
				t.Errorf("contrast %s on %s = %.2f:1, want at least %.1f:1", test.foreground, test.background, ratio, test.minimum)
			}
		})
	}
}

func contrastRatio(foreground, background string) float64 {
	fg := relativeLuminance(foreground)
	bg := relativeLuminance(background)
	if fg > bg {
		return (fg + 0.05) / (bg + 0.05)
	}
	return (bg + 0.05) / (fg + 0.05)
}

func relativeLuminance(color string) float64 {
	color = strings.TrimPrefix(color, "#")
	var channels [3]float64
	for i := range channels {
		value, err := strconv.ParseUint(color[i*2:i*2+2], 16, 8)
		if err != nil {
			panic(fmt.Sprintf("invalid test color %q: %v", color, err))
		}
		n := float64(value) / 255
		if n <= 0.04045 {
			channels[i] = n / 12.92
		} else {
			channels[i] = math.Pow((n+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*channels[0] + 0.7152*channels[1] + 0.0722*channels[2]
}

func TestReederS5RecoveryIsCSPAndMutationSafe(t *testing.T) {
	if err := GenerateJavascriptBundles(false); err != nil {
		t.Fatal(err)
	}
	data := JavascriptBundles["app.js"].Data
	for _, forbidden := range [][]byte{
		[]byte(`location.assign(form.action)`),
		[]byte(`data.rcPull`),
		[]byte(`data.gestures`),
	} {
		if bytes.Contains(data, forbidden) {
			t.Errorf("bundle contains stale mutation/cache pattern %q", forbidden)
		}
	}
	for _, required := range [][]byte{
		[]byte("new WeakSet"),
		[]byte("picoflux:reeder:before-navigate"),
		[]byte(`data-nav=`),
	} {
		if !bytes.Contains(data, required) {
			t.Errorf("bundle missing %q", required)
		}
	}
}

func TestReederJavascriptBundleUsesSharedPolicyHook(t *testing.T) {
	if err := GenerateJavascriptBundles(false); err != nil {
		t.Fatalf("GenerateJavascriptBundles() error: %v", err)
	}
	bundle, ok := JavascriptBundles["app.js"]
	if !ok {
		t.Fatal("app.js bundle is missing")
	}
	for _, token := range [][]byte{
		[]byte(`trustedTypes.createPolicy("html"`),
		[]byte("picofluxHTMLPolicy"),
		[]byte("picofluxInitializeRoot"),
		[]byte("history.pushState"),
		[]byte("/reeder/sources"),
		[]byte("pointerdown"),
		[]byte("IntersectionObserver"),
		[]byte("rc-focus-word"),
		[]byte("rc-lightbox"),
	} {
		if !bytes.Contains(bundle.Data, token) {
			t.Errorf("app.js bundle is missing %q", token)
		}
	}
	if bytes.Contains(bundle.Data, []byte(`.dataset.gestures`)) || bytes.Contains(bundle.Data, []byte(`.dataset.rcPull`)) {
		t.Error("gesture binding guards must not be serialized into pane HTML")
	}
	if count := bytes.Count(bundle.Data, []byte(`createPolicy("html"`)); count != 1 {
		t.Errorf("html Trusted Types policy creation count = %d, want 1", count)
	}
}

func TestReederGlyphsAreBundled(t *testing.T) {
	if err := GenerateBinaryBundles(); err != nil {
		t.Fatalf("GenerateBinaryBundles() error: %v", err)
	}

	sprite, ok := BinaryBundles["sprite.svg"]
	if !ok {
		t.Fatal("BinaryBundles does not contain sprite.svg")
	}
	for _, name := range []string{
		"chevron-left", "chevron-right", "page-first", "page-last", "more", "close", "dot", "lines", "filter",
		"search", "share", "star", "reader", "later", "check-circle", "arrow-up",
		"arrow-down", "external", "copy", "link", "focus",
	} {
		if !bytes.Contains(sprite.Data, []byte(`id="icon-`+name+`"`)) {
			t.Errorf("sprite.svg bundle is missing icon %q", name)
		}
	}
}
