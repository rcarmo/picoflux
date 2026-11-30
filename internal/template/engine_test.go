// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package template // import "miniflux.app/v2/internal/template"

import (
	"bytes"
	"sync"
	"testing"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/ui/static"
)

func TestRenderIncludesLocalIconSprite(t *testing.T) {
	previousOptions, previousBundles := config.Opts, static.BinaryBundles
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() {
		config.Opts = previousOptions
		static.BinaryBundles = previousBundles
	})
	if err := static.GenerateBinaryBundles(); err != nil {
		t.Fatal(err)
	}

	engine := NewEngine("/reader")
	engine.ParseTemplates()
	page := engine.Render("login.html", map[string]any{"language": "en_US", "theme": "eink"})
	if bytes.Count(page, []byte(`id="icon-star"`)) != 1 {
		t.Fatal("expected exactly one star symbol ID in the document")
	}
	if !bytes.Contains(page, []byte(`<template id="icon-template-star">`)) ||
		!bytes.Contains(page, []byte(`href="#icon-star" xlink:href="#icon-star"`)) {
		t.Fatal("expected the star button template to reference the local sprite")
	}
	if bytes.Contains(page, []byte(`sprite.svg#`)) {
		t.Fatal("button icons must not reference an external SVG")
	}
}

// TestRenderConcurrency renders the same template concurrently in different
// languages. Because Render binds per-request, language-specific functions
// ("t", "plural", "elapsed") onto the template, doing so on a shared template
// while other requests execute it corrupts the output: a request can be served
// another request's language. Each concurrent render must match the output of
// the equivalent sequential render for its language.
func TestRenderConcurrency(t *testing.T) {
	engine := NewEngine("")
	engine.ParseTemplates()

	languages := []string{"en_US", "fr_FR", "de_DE", "es_ES", "pt_BR", "ru_RU", "zh_CN", "it_IT"}

	newData := func(language string) map[string]any {
		return map[string]any{"language": language, "theme": "system_serif"}
	}

	// Establish the expected output for each language sequentially.
	expected := make(map[string][]byte, len(languages))
	for _, language := range languages {
		expected[language] = engine.Render("offline.html", newData(language))
	}

	const iterations = 300

	var wg sync.WaitGroup
	var mu sync.Mutex
	mismatches := make(map[string]int)

	for i := 0; i < iterations; i++ {
		language := languages[i%len(languages)]
		wg.Add(1)
		go func(language string) {
			defer wg.Done()
			got := engine.Render("offline.html", newData(language))
			if !bytes.Equal(got, expected[language]) {
				mu.Lock()
				mismatches[language]++
				mu.Unlock()
			}
		}(language)
	}
	wg.Wait()

	if len(mismatches) > 0 {
		total := 0
		for _, n := range mismatches {
			total += n
		}
		t.Fatalf("concurrent Render produced wrong output for %d/%d requests (wrong-language translations); per-language mismatches: %v", total, iterations, mismatches)
	}
}
