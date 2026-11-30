// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package static

import (
	"bytes"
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
	} {
		if !bytes.Contains(bundle.Data, token) {
			t.Errorf("reeder.css bundle is missing %q", token)
		}
	}
	if bytes.Contains(bundle.Data, []byte("/* Reeder Classic theme")) {
		t.Error("reeder.css bundle still contains its source comment; minification did not run")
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
		"chevron-left", "chevron-right", "more", "close", "dot", "lines", "filter",
		"search", "share", "star", "reader", "later", "check-circle", "arrow-up",
		"arrow-down", "external", "copy", "link", "focus",
	} {
		if !bytes.Contains(sprite.Data, []byte(`id="icon-`+name+`"`)) {
			t.Errorf("sprite.svg bundle is missing icon %q", name)
		}
	}
}
