// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"strings"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/model"
)

func TestEntryExcerpt(t *testing.T) {
	tests := []struct {
		name string
		html string
		n    int
		want string
	}{
		{"empty", "", 20, ""},
		{"zero limit", "hello", 0, ""},
		{"text only", "plain text", 100, "plain text"},
		{"entities and whitespace", "<p>Hello&nbsp; &amp;\n <b>world</b></p>", 100, "Hello & world"},
		{"block boundaries", "<p>one</p><div>two</div><ul><li>three</li></ul>", 100, "one two three"},
		{"ignores executable text", "<p>Visible</p><script>not visible</script><style>also hidden</style>", 100, "Visible"},
		{"truncated on word", "alpha beta gamma delta", 16, "alpha beta…"},
		{"long first word", "supercalifragilistic", 8, "supercal…"},
		{"malformed html", "<p>alpha <em>beta", 100, "alpha beta"},
		{"malformed entity", "<p>safe &#xZZ; text", 100, "safe &#xZZ; text"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := entryExcerpt(test.html, test.n); got != test.want {
				t.Errorf("entryExcerpt(%q, %d) = %q, want %q", test.html, test.n, got, test.want)
			}
		})
	}
}

func TestEntryThumbnail(t *testing.T) {
	previous := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previous })

	tests := []struct {
		name  string
		entry *model.Entry
		want  string
		proxy bool
	}{
		{"nil entry", nil, "", false},
		{
			name: "image enclosure preferred",
			entry: &model.Entry{
				Content: `<img src="https://example.com/content.jpg">`,
				Enclosures: model.EnclosureList{
					{URL: "https://example.com/audio.mp3", MimeType: "audio/mpeg"},
					{URL: "https://example.com/enclosure.png", MimeType: "image/png"},
				},
			},
			want: "https://example.com/enclosure.png",
		},
		{"content src", &model.Entry{Content: `<p><img alt="x" src="https://example.com/src.jpg"></p>`}, "https://example.com/src.jpg", false},
		{"srcset first valid", &model.Entry{Content: `<img src="data:image/png,x" srcset="/relative.png 1x, https://example.com/one.png 1x, https://example.com/two.png 2x">`}, "https://example.com/one.png", false},
		{"rejects earlier data icon", &model.Entry{Content: `<img alt="icon" src="data:image/png,x"><img alt="lead" srcset="file:///bad 1x, https://example.com/lead.png 2x">`}, "https://example.com/lead.png", false},
		{"invalid enclosure then content", &model.Entry{Content: `<img src="https://example.com/content.jpg">`, Enclosures: model.EnclosureList{{URL: "file:///tmp/a.png", MimeType: "image/png"}}}, "https://example.com/content.jpg", false},
		{"relative ignored", &model.Entry{Content: `<img src="/relative.jpg">`}, "", false},
		{"data ignored", &model.Entry{Content: `<img src="data:image/png;base64,abc">`}, "", false},
		{"malformed tolerated", &model.Entry{Content: `<img src="https://example.com/malformed.jpg"`}, "", false},
		{"http proxied by default", &model.Entry{Content: `<img src="http://example.com/private.jpg">`}, "", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := entryThumbnail(test.entry)
			if test.proxy {
				if !strings.HasPrefix(got, "/proxy/") {
					t.Errorf("entryThumbnail() = %q, want relative media-proxy URL", got)
				}
				return
			}
			if got != test.want {
				t.Errorf("entryThumbnail() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestEntryContentWithoutHero(t *testing.T) {
	content := `<p>Body</p><img src="https://example.com/hero.jpg"><p>Tail</p>`
	withoutEnclosure := entryContentWithoutHero(&model.Entry{Content: content})
	if strings.Contains(withoutEnclosure, "hero.jpg") {
		t.Errorf("content hero was not removed: %s", withoutEnclosure)
	}

	matching := entryContentWithoutHero(&model.Entry{Content: content, Enclosures: model.EnclosureList{{URL: "https://example.com/hero.jpg", MimeType: "image/jpeg"}}})
	if strings.Contains(matching, "hero.jpg") {
		t.Errorf("duplicate enclosure hero was retained: %s", matching)
	}

	different := entryContentWithoutHero(&model.Entry{Content: content, Enclosures: model.EnclosureList{{URL: "https://example.com/enclosure.jpg", MimeType: "image/jpeg"}}})
	if !strings.Contains(different, "hero.jpg") {
		t.Errorf("distinct content image was removed: %s", different)
	}

	ignored := `<img alt="icon" src="data:image/png,x"><img alt="lead" src="https://example.com/lead.jpg"><p>Tail</p>`
	selected := &model.Entry{Content: ignored}
	removed := entryContentWithoutHero(selected)
	if !strings.Contains(removed, "data:image/png,x") || strings.Contains(removed, "lead.jpg") {
		t.Errorf("wrong image removed after rejected candidate: %s", removed)
	}
	if got := entryThumbnailAlt(selected); got != "lead" {
		t.Errorf("thumbnail alt = %q, want lead", got)
	}
}

func TestReederPreviewKeepsValidSrcsetFallback(t *testing.T) {
	previous := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previous })
	for _, content := range []string{
		`<img srcset="https://example.com/image.jpg 1x" src="data:image/png;base64,abc" alt="fallback">`,
		`<img src="data:image/png;base64,abc" srcset="https://example.com/image.jpg 1x" alt="fallback">`,
	} {
		preview := reederEntryPreview(&model.Entry{Content: content}, 140)
		if preview.Thumbnail != "https://example.com/image.jpg" || preview.ThumbnailAlt != "fallback" {
			t.Errorf("preview = %+v for %s", preview, content)
		}
	}
}

func TestEntryThumbnailHonorsDisabledImageProxy(t *testing.T) {
	previous := config.Opts
	t.Cleanup(func() { config.Opts = previous })
	t.Setenv("MEDIA_PROXY_MODE", "none")
	t.Setenv("MEDIA_PROXY_RESOURCE_TYPES", "image")
	var err error
	config.Opts, err = config.NewConfigParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}

	got := entryThumbnail(&model.Entry{Content: `<img src="http://example.com/plain.jpg">`})
	if got != "http://example.com/plain.jpg" {
		t.Errorf("entryThumbnail() = %q, want direct URL with proxy disabled", got)
	}
}

func TestLocalizedEntryDateline(t *testing.T) {
	printer := locale.NewPrinter("en_US")
	got := localizedFullDate(printer, "UTC", time.Date(2026, time.October, 18, 18, 1, 0, 0, time.UTC))
	if got != "Sunday, October 18, 2026 at 6:01 PM" {
		t.Errorf("localized dateline = %q", got)
	}
}

func TestLocalizedDayGroup(t *testing.T) {
	printer := locale.NewPrinter("en_US")
	utc := "UTC"
	now := time.Now().UTC()
	if got := localizedDayGroup(printer, utc, now); got != "Today" {
		t.Errorf("today group = %q", got)
	}
	if got := localizedDayGroup(printer, utc, now.Add(-24*time.Hour)); got != "Yesterday" {
		t.Errorf("yesterday group = %q", got)
	}
	if got := localizedDayGroup(printer, utc, time.Date(2020, time.January, 6, 12, 0, 0, 0, time.UTC)); got != "Monday, January 6, 2020" {
		t.Errorf("full date = %q", got)
	}
	if got := localizedDayGroup(printer, "America/New_York", time.Now().UTC()); got != "Today" {
		t.Errorf("timezone-local today = %q", got)
	}
}

func BenchmarkEntryExcerpt(b *testing.B) {
	input := `<article><p>` + strings.Repeat("A comfortable measure for thoughtful reading. ", 20) + `</p><img src="https://example.com/a.jpg"></article>`
	b.ReportAllocs()
	for b.Loop() {
		_ = entryExcerpt(input, 140)
	}
}

func BenchmarkEntryThumbnail(b *testing.B) {
	previous := config.Opts
	config.Opts = config.NewConfigOptions()
	defer func() { config.Opts = previous }()
	entry := &model.Entry{Content: `<p>Lead</p><img src="https://example.com/image-one.jpg" srcset="https://example.com/image-two.jpg 2x">`}
	b.ReportAllocs()
	for b.Loop() {
		_ = entryThumbnail(entry)
	}
}
