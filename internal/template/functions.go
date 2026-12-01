// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package template // import "miniflux.app/v2/internal/template"

import (
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/crypto"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/mediaproxy"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/reader/sanitizer"
	"miniflux.app/v2/internal/timezone"
	"miniflux.app/v2/internal/ui/static"
	"miniflux.app/v2/internal/urllib"

	"github.com/PuerkitoBio/goquery"
	xhtml "golang.org/x/net/html"
)

type funcMap struct {
	basePath  string
	iconPaths map[string]string
}

// Map returns a map of template functions that are compiled during template parsing.
func (f *funcMap) Map() template.FuncMap {
	// Pre-compute every icon URL once, as iconPath is called a lot during pages rendering.
	f.iconPaths = make(map[string]string, len(static.BinaryBundles))
	for filename, bundle := range static.BinaryBundles {
		f.iconPaths[filename] = f.basePath + "/icon/" + bundle.Checksum + "/" + filename
	}
	// The sprite is a trusted, embedded asset. Keep its markup in the page
	// so button icons don't depend on external SVG references.
	iconSprite := template.HTML(static.BinaryBundles["sprite.svg"].Data)
	return template.FuncMap{
		"iconSprite":     func() template.HTML { return iconSprite },
		"contains":       strings.Contains,
		"csp":            csp,
		"startsWith":     strings.HasPrefix,
		"formatFileSize": formatFileSize,
		"dict":           dict,
		"truncate":       truncate,
		"firstRune": func(value string) string {
			for _, r := range strings.TrimSpace(value) {
				return string(r)
			}
			return ""
		},
		"isEmail":          isEmail,
		"baseURL":          config.Opts.BaseURL,
		"apiEnabled":       config.Opts.HasAPI,
		"rootURL":          config.Opts.RootURL,
		"disableLocalAuth": config.Opts.DisableLocalAuth,
		"oidcProviderName": config.Opts.OAuth2OIDCProviderName,
		"hasOAuth2Provider": func(provider string) bool {
			return config.Opts.OAuth2Provider() == provider
		},
		"hasAuthProxy": func() bool {
			return config.Opts.AuthProxyHeader() != ""
		},
		"routePath": func(format string, args ...any) string {
			if len(args) > 0 {
				return f.basePath + fmt.Sprintf(format, args...)
			}
			return f.basePath + format
		},
		"untrustedURL": untrustedURL,
		"safeCSS": func(str string) template.CSS {
			return template.CSS(str)
		},
		"safeJS": func(str string) template.JS {
			return template.JS(str)
		},
		"safeHTML": func(str string) template.HTML {
			return template.HTML(str)
		},
		"proxyFilter":     mediaproxy.RewriteDocumentWithRelativeProxyURL,
		"einkImageFilter": mediaproxy.RewriteDocumentWithEInkImageProxyURL,
		"einkImageURL":    mediaproxy.EInkImageRelativeURL,
		"proxyURL": func(link string) string {
			mediaProxyMode := config.Opts.MediaProxyMode()

			if mediaProxyMode == "all" || (mediaProxyMode != "none" && !urllib.IsHTTPS(link)) {
				return mediaproxy.ProxifyRelativeURL(link)
			}

			return link
		},
		"mustBeProxyfied": func(mediaType string) bool {
			return slices.Contains(config.Opts.MediaProxyResourceTypes(), mediaType)
		},
		"domain": urllib.Domain,
		"replace": func(str, old, new string) string {
			return strings.Replace(str, old, new, 1)
		},
		"isodate": func(ts time.Time) string {
			return ts.Format("2006-01-02 15:04:05")
		},
		"theme_color":             model.ThemeColor,
		"entryExcerpt":            entryExcerpt,
		"entryThumbnail":          entryThumbnail,
		"entryThumbnailAlt":       entryThumbnailAlt,
		"entryContentWithoutHero": entryContentWithoutHero,
		"reederEntryPreview":      reederEntryPreview,
		"reederArticle":           reederArticle,
		"dayGroup": func(tz string, t time.Time) string {
			return localizedDayGroup(locale.NewPrinter("en_US"), tz, t)
		},
		"entryListTime": entryListTime,
		"entryDateline": func(tz string, t time.Time) string {
			return localizedFullDate(locale.NewPrinter("en_US"), tz, t)
		},
		"iconPath": f.iconPath,
		"icon":     icon,
		"nonce": func() string {
			return crypto.GenerateRandomStringHex(16)
		},
		"deRef":     func(i *int) int { return *i },
		"duration":  duration,
		"urlEncode": url.PathEscape,
		"subtract": func(a, b int) int {
			return a - b
		},
		"queryString": func(params map[string]any) string {
			if len(params) == 0 {
				return ""
			}

			values := url.Values{}
			for key, value := range params {
				switch v := value.(type) {
				case string:
					if v != "" {
						values.Set(key, v)
					}
				case int:
					if v != 0 {
						values.Set(key, strconv.Itoa(v))
					}
				case int64:
					if v != 0 {
						values.Set(key, strconv.FormatInt(v, 10))
					}
				case bool:
					if v {
						values.Set(key, "1")
					}
				default:
					if value != nil {
						str := fmt.Sprint(value)
						if str != "" {
							values.Set(key, str)
						}
					}
				}
			}

			encoded := values.Encode()
			if encoded == "" {
				return ""
			}

			return "?" + encoded
		},

		// These functions are overridden at runtime after parsing.
		"elapsed": func(timezone string, t time.Time) string {
			return ""
		},
		"t": func(key any, args ...any) string {
			return ""
		},
		"plural": func(key string, n int, args ...any) string {
			return ""
		},
	}
}

func (f *funcMap) iconPath(filename string) string {
	return f.iconPaths[filename]
}

func icon(iconName string) template.HTML {
	// xlink:href supports older SVG implementations used by some e-readers.
	ref := "#icon-" + iconName
	return template.HTML(`<svg class="icon" aria-hidden="true" focusable="false"><use href="` + ref + `" xlink:href="` + ref + `"/></svg>`)
}

func entryExcerpt(htmlDocument string, n int) string {
	if n <= 0 || htmlDocument == "" {
		return ""
	}

	tokenizer := xhtml.NewTokenizer(strings.NewReader(htmlDocument))
	var text strings.Builder
	ignoredDepth := 0
	for {
		switch tokenType := tokenizer.Next(); tokenType {
		case xhtml.ErrorToken:
			return truncateExcerpt(strings.TrimSpace(text.String()), n)
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, _ := tokenizer.TagName()
			switch strings.ToLower(string(name)) {
			case "script", "style", "template", "noscript":
				ignoredDepth++
			case "br", "p", "div", "li", "ul", "ol", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "section", "article", "figure":
				if ignoredDepth == 0 {
					text.WriteByte(' ')
				}
			}
		case xhtml.EndTagToken:
			name, _ := tokenizer.TagName()
			if ignoredDepth > 0 && (string(name) == "script" || string(name) == "style" || string(name) == "template" || string(name) == "noscript") {
				ignoredDepth--
			} else if ignoredDepth == 0 {
				text.WriteByte(' ')
			}
		case xhtml.TextToken:
			if ignoredDepth == 0 {
				text.WriteString(string(tokenizer.Text()))
			}
		}
	}
}

func truncateExcerpt(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}

	prefix := runes[:n]
	cut := len(prefix)
	for cut > 0 && !unicode.IsSpace(prefix[cut-1]) {
		cut--
	}
	if cut == 0 {
		cut = n
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}

type reederPreview struct {
	Excerpt      string
	Thumbnail    string
	ThumbnailAlt string
}

func reederEntryPreview(entry *model.Entry, excerptLength int) reederPreview {
	preview := reederPreview{}
	if entry == nil {
		return preview
	}
	preferredURL := ""
	preferredMime := ""
	for _, enclosure := range entry.Enclosures {
		if enclosure == nil || !strings.HasPrefix(strings.ToLower(enclosure.MimeType), "image/") {
			continue
		}
		if preferredURL = usableThumbnailURL(enclosure.URL); preferredURL != "" {
			preferredMime = enclosure.MimeType
			break
		}
	}

	var text strings.Builder
	text.Grow(min(len(entry.Content), excerptLength*4))
	ignoredDepth := 0
	firstImageURL, firstImageAlt := "", ""
	preferredAlt := ""
	tokenizer := xhtml.NewTokenizer(strings.NewReader(entry.Content))
	for {
		tokenType := tokenizer.Next()
		switch tokenType {
		case xhtml.ErrorToken:
			preview.Excerpt = truncateExcerpt(strings.TrimSpace(text.String()), excerptLength)
			chosenURL := firstImageURL
			alt := firstImageAlt
			mime := "image/*"
			if preferredURL != "" {
				chosenURL, alt, mime = preferredURL, preferredAlt, preferredMime
			}
			preview.Thumbnail = proxifyThumbnailURL(chosenURL, mime)
			preview.ThumbnailAlt = alt
			return preview
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			nameBytes, _ := tokenizer.TagName()
			name := string(nameBytes)
			switch name {
			case "script", "style", "template", "noscript":
				ignoredDepth++
			case "br", "p", "div", "li", "ul", "ol", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "section", "article", "figure":
				if ignoredDepth == 0 {
					text.WriteByte(' ')
				}
			case "img":
				alt, src, srcset := "", "", ""
				for {
					key, value, more := tokenizer.TagAttr()
					switch string(key) {
					case "alt":
						alt = string(value)
					case "src":
						src = usableThumbnailURL(string(value))
					case "srcset":
						for _, source := range sanitizer.ParseSrcSetAttribute(string(value)) {
							if srcset = usableThumbnailURL(source.ImageURL); srcset != "" {
								break
							}
						}
					}
					if !more {
						break
					}
				}
				candidate := src
				if candidate == "" {
					candidate = srcset
				}
				if firstImageURL == "" && candidate != "" {
					firstImageURL, firstImageAlt = candidate, alt
				}
				if candidate == preferredURL && preferredAlt == "" {
					preferredAlt = alt
				}
			}
		case xhtml.EndTagToken:
			nameBytes, _ := tokenizer.TagName()
			name := string(nameBytes)
			if ignoredDepth > 0 && (name == "script" || name == "style" || name == "template" || name == "noscript") {
				ignoredDepth--
			} else if ignoredDepth == 0 {
				text.WriteByte(' ')
			}
		case xhtml.TextToken:
			if ignoredDepth == 0 && text.Len() < excerptLength*8 {
				text.Write(tokenizer.Text())
			}
		}
	}
}

type reederArticleView struct {
	Thumbnail    string
	ThumbnailAlt string
	Body         string
}

func reederArticle(entry *model.Entry) reederArticleView {
	article := reederArticleView{}
	if entry == nil {
		return article
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(entry.Content))
	if err != nil {
		article.Body = entry.Content
		return article
	}
	selection := selectEntryThumbnailFromDocument(entry, doc)
	article.Thumbnail = proxifyThumbnailURL(selection.URL, selection.MimeType)
	article.ThumbnailAlt = selection.Alt
	if selection.ImageIndex >= 0 {
		doc.Find("img").Eq(selection.ImageIndex).Remove()
	}
	if body, err := doc.FindMatcher(goquery.Single("body")).Html(); err == nil {
		article.Body = body
	} else {
		article.Body = entry.Content
	}
	return article
}

type entryThumbnailSelection struct {
	URL        string
	MimeType   string
	ImageIndex int
	Alt        string
	Enclosure  bool
}

func selectEntryThumbnail(entry *model.Entry) entryThumbnailSelection {
	if entry == nil {
		return entryThumbnailSelection{ImageIndex: -1}
	}
	doc, _ := goquery.NewDocumentFromReader(strings.NewReader(entry.Content))
	return selectEntryThumbnailFromDocument(entry, doc)
}

func selectEntryThumbnailFromDocument(entry *model.Entry, doc *goquery.Document) entryThumbnailSelection {
	selection := entryThumbnailSelection{ImageIndex: -1}
	for _, enclosure := range entry.Enclosures {
		if enclosure == nil || !strings.HasPrefix(strings.ToLower(enclosure.MimeType), "image/") {
			continue
		}
		if raw := usableThumbnailURL(enclosure.URL); raw != "" {
			selection.URL = raw
			selection.MimeType = enclosure.MimeType
			selection.Enclosure = true
			if doc != nil {
				doc.Find("img").EachWithBreak(func(index int, image *goquery.Selection) bool {
					if candidateURL, alt := firstUsableImageURL(image); candidateURL == raw {
						selection.ImageIndex = index
						selection.Alt = alt
						return false
					}
					return true
				})
			}
			return selection
		}
	}
	if doc == nil {
		return selection
	}

	doc.Find("img").EachWithBreak(func(index int, image *goquery.Selection) bool {
		if raw, alt := firstUsableImageURL(image); raw != "" {
			selection.URL = raw
			selection.MimeType = "image/*"
			selection.ImageIndex = index
			selection.Alt = alt
			return false
		}
		return true
	})
	return selection
}

func firstUsableImageURL(image *goquery.Selection) (string, string) {
	alt, _ := image.Attr("alt")
	if source, ok := image.Attr("src"); ok {
		if raw := usableThumbnailURL(source); raw != "" {
			return raw, alt
		}
	}
	if sourceSet, ok := image.Attr("srcset"); ok {
		for _, candidate := range sanitizer.ParseSrcSetAttribute(sourceSet) {
			if raw := usableThumbnailURL(candidate.ImageURL); raw != "" {
				return raw, alt
			}
		}
	}
	return "", alt
}

func entryThumbnail(entry *model.Entry) string {
	selection := selectEntryThumbnail(entry)
	if selection.URL == "" {
		return ""
	}
	return proxifyThumbnailURL(selection.URL, selection.MimeType)
}

func entryThumbnailAlt(entry *model.Entry) string {
	return selectEntryThumbnail(entry).Alt
}

func entryContentWithoutHero(entry *model.Entry) string {
	if entry == nil || entry.Content == "" {
		return ""
	}
	selection := selectEntryThumbnail(entry)
	if selection.ImageIndex < 0 {
		return entry.Content
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(entry.Content))
	if err != nil {
		return entry.Content
	}
	doc.Find("img").Eq(selection.ImageIndex).Remove()
	body, err := doc.FindMatcher(goquery.Single("body")).Html()
	if err != nil {
		return entry.Content
	}
	return body
}

func usableThumbnailURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || (!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) {
		return ""
	}
	return parsed.String()
}

func proxifyThumbnailURL(mediaURL, mimeType string) string {
	if mediaproxy.ShouldProxifyURLWithMimeType(mediaURL, mimeType, config.Opts.MediaProxyMode(), config.Opts.MediaProxyResourceTypes()) {
		return mediaproxy.ProxifyRelativeURL(mediaURL)
	}
	return mediaURL
}

func entryListTime(tz string, t time.Time) string {
	localized := timezone.Convert(tz, t)
	now := timezone.Convert(tz, time.Now())
	if localized.Year() == now.Year() && localized.YearDay() == now.YearDay() {
		return localized.Format("3:04 PM")
	}
	if now.Sub(localized) < 6*24*time.Hour {
		return localized.Format("Mon 3:04 PM")
	}
	if localized.Year() == now.Year() {
		return localized.Format("Jan 2")
	}
	return localized.Format("Jan 2, 2006")
}

func localizedFullDate(printer *locale.Printer, tz string, t time.Time) string {
	localizedTime := timezone.Convert(tz, t)
	weekday := printer.Print("date.weekday." + strings.ToLower(localizedTime.Weekday().String()))
	month := printer.Print("date.month." + strings.ToLower(localizedTime.Month().String()))
	return printer.Printf("date.full", weekday, month, localizedTime.Day(), localizedTime.Year()) + " at " + localizedTime.Format("3:04 PM")
}

func localizedDayGroup(printer *locale.Printer, tz string, t time.Time) string {
	localizedTime := timezone.Convert(tz, t)
	localizedNow := timezone.Convert(tz, time.Now())
	localizedDate := time.Date(localizedTime.Year(), localizedTime.Month(), localizedTime.Day(), 0, 0, 0, 0, localizedTime.Location())
	today := time.Date(localizedNow.Year(), localizedNow.Month(), localizedNow.Day(), 0, 0, 0, 0, localizedNow.Location())

	switch {
	case localizedDate.Equal(today):
		return printer.Print("date.today")
	case localizedDate.Equal(today.AddDate(0, 0, -1)):
		return printer.Print("date.yesterday")
	}

	weekday := printer.Print("date.weekday." + strings.ToLower(localizedTime.Weekday().String()))
	month := printer.Print("date.month." + strings.ToLower(localizedTime.Month().String()))
	return printer.Printf("date.full", weekday, month, localizedTime.Day(), localizedTime.Year())
}

func csp(user *model.User, nonce string) string {
	policies := map[string]string{
		"default-src":               "'none'",
		"frame-src":                 "*",
		"img-src":                   "* data:",
		"manifest-src":              "'self'",
		"media-src":                 "*",
		"require-trusted-types-for": "'script'",
		"script-src":                "'nonce-" + nonce + "' 'strict-dynamic'",
		"style-src":                 "'nonce-" + nonce + "'",
		"trusted-types":             "html url",
		"connect-src":               "'self'",
	}

	if user != nil {
		if user.ExternalFontHosts != "" {
			policies["font-src"] = user.ExternalFontHosts
			if user.Stylesheet != "" {
				policies["style-src"] += " " + user.ExternalFontHosts
			}
		}
	}

	var policy strings.Builder
	policy.Grow(350)
	for key, value := range policies {
		policy.WriteString(key)
		policy.WriteString(" ")
		policy.WriteString(value)
		policy.WriteString("; ")
	}

	return `<meta http-equiv="Content-Security-Policy" content="` + policy.String() + `">`
}

func dict(values ...any) (map[string]any, error) {
	if len(values)%2 != 0 {
		return nil, errors.New("dict expects an even number of arguments")
	}
	dict := make(map[string]any, len(values)/2)
	for i := 0; i < len(values); i += 2 {
		key, ok := values[i].(string)
		if !ok {
			return nil, errors.New("dict keys must be strings")
		}
		dict[key] = values[i+1]
	}
	return dict, nil
}

func truncate(str string, max int) string {
	if max <= 0 {
		panic("truncate: max must be greater than zero")
	}

	// Template callers pass feed titles from remote content. Scanning and
	// allocating the entire untrusted input just to truncate it could create a
	// denial-of-service risk, so stop as soon as we reach the requested limit.
	runeCount := 0
	for i := range str {
		if runeCount == max {
			return str[:i] + "…"
		}
		runeCount++
	}

	return str
}

func isEmail(str string) bool {
	_, err := mail.ParseAddress(str)
	return err == nil
}

// untrustedURL validates a feed-supplied URL against the sanitizer's scheme
// allowlist before exposing it to html/template. Returns "#" for unsafe URLs
// (e.g. javascript:, data:) so anchors render as inert links.
//
// Go's built-in html/template URL filter only allows http(s), mailto, and
// relative URLs — too narrow for feeds which legitimately use schemes like
// magnet:, feed:, webcal:, and tel:.
func untrustedURL(rawURL string) template.URL {
	if !sanitizer.HasValidURIScheme(rawURL) {
		return template.URL("#")
	}
	return template.URL(rawURL)
}

// Returns the duration in human readable format (hours and minutes).
func duration(t time.Time) string {
	return durationImpl(t, time.Now())
}

// Accepts now argument for easy testing
func durationImpl(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}

	if diff := t.Sub(now); diff >= 0 {
		// Round to nearest second to get e.g. "14m56s" rather than "14m56.245483933s"
		return diff.Round(time.Second).String()
	}
	return ""
}

func elapsedTime(printer *locale.Printer, tz string, t time.Time) string {
	if t.IsZero() {
		return printer.Print("time_elapsed.not_yet")
	}

	now := timezone.Now(tz)
	t = timezone.Convert(tz, t)
	if now.Before(t) {
		return printer.Print("time_elapsed.not_yet")
	}

	diff := now.Sub(t)
	// Duration in seconds
	s := diff.Seconds()
	// Duration in days
	d := int(s / 86400)
	switch {
	case s < 60:
		return printer.Print("time_elapsed.now")
	case s < 3600:
		minutes := int(diff.Minutes())
		return printer.Plural("time_elapsed.minutes", minutes, minutes)
	case s < 86400:
		hours := int(diff.Hours())
		return printer.Plural("time_elapsed.hours", hours, hours)
	case d == 1:
		return printer.Print("time_elapsed.yesterday")
	case d < 21:
		return printer.Plural("time_elapsed.days", d, d)
	case d < 31:
		weeks := int(math.Round(float64(d) / 7))
		return printer.Plural("time_elapsed.weeks", weeks, weeks)
	case d < 365:
		months := int(math.Round(float64(d) / 30))
		return printer.Plural("time_elapsed.months", months, months)
	default:
		years := int(math.Round(float64(d) / 365))
		return printer.Plural("time_elapsed.years", years, years)
	}
}

func formatFileSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	base := math.Log(float64(b)) / math.Log(unit)
	number := math.Pow(unit, base-math.Floor(base))
	return fmt.Sprintf("%.1f %ciB", number, "KMGTPE"[int64(base)-1])
}
