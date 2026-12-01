// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package template // import "miniflux.app/v2/internal/template"

import (
	"bytes"
	"embed"
	"html/template"
	"sync"
	"time"

	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/timezone"
)

//go:embed templates/common/*.html
var commonTemplateFiles embed.FS

//go:embed templates/views/*.html
var viewTemplateFiles embed.FS

// Engine handles the templating system.
type Engine struct {
	templates map[string]*template.Template
	funcMap   *funcMap
	localized sync.Map
}

// NewEngine returns a new template engine.
func NewEngine(basePath string) *Engine {
	return &Engine{
		templates: make(map[string]*template.Template),
		funcMap:   &funcMap{basePath: basePath},
	}
}

func (e *Engine) ParseTemplates() {
	e.localized.Clear()
	funcMap := e.funcMap.Map()
	templates := map[string][]string{ // this isn't a global variable so that it can be garbage-collected.
		"about.html":               {"layout.html", "settings_menu.html"},
		"all_entries.html":         {"item_meta.html", "layout.html", "pagination.html"},
		"add_subscription.html":    {"feed_menu.html", "layout.html", "settings_menu.html"},
		"api_keys.html":            {"layout.html", "settings_menu.html"},
		"starred_entries.html":     {"item_meta.html", "layout.html", "pagination.html"},
		"categories.html":          {"layout.html"},
		"category_entries.html":    {"item_meta.html", "layout.html", "pagination.html"},
		"category_feeds.html":      {"feed_list.html", "layout.html"},
		"choose_subscription.html": {"feed_menu.html", "layout.html"},
		"create_api_key.html":      {"layout.html", "settings_menu.html"},
		"create_category.html":     {"layout.html"},
		"create_user.html":         {"layout.html", "settings_menu.html"},
		"edit_category.html":       {"layout.html", "settings_menu.html"},
		"edit_feed.html":           {"layout.html"},
		"edit_user.html":           {"layout.html", "settings_menu.html"},
		"entry.html":               {"layout.html"},
		"feed_entries.html":        {"item_meta.html", "layout.html", "pagination.html"},
		"feeds.html":               {"feed_list.html", "feed_menu.html", "item_meta.html", "layout.html", "pagination.html"},
		"history_entries.html":     {"item_meta.html", "layout.html", "pagination.html"},
		"import.html":              {"feed_menu.html", "layout.html"},
		"integrations.html":        {"layout.html", "settings_menu.html"},
		"login.html":               {"layout.html"},
		"offline.html":             {},
		"reeder_sources.html":      {},
		"search.html":              {"item_meta.html", "layout.html", "pagination.html"},
		"sessions.html":            {"layout.html", "settings_menu.html"},
		"settings.html":            {"layout.html", "settings_menu.html"},
		"shared_entries.html":      {"layout.html", "pagination.html"},
		"tag_entries.html":         {"item_meta.html", "layout.html", "pagination.html"},
		"unread_entries.html":      {"item_meta.html", "layout.html", "pagination.html"},
		"users.html":               {"layout.html", "settings_menu.html"},
		"webauthn_rename.html":     {"layout.html"},
	}

	for name, dependencies := range templates {
		tpl := template.New("").Funcs(funcMap)
		dependencies = append(dependencies, "reeder_layout.html", "reeder_sources.html", "pagination.html")
		for _, dependency := range dependencies {
			template.Must(tpl.ParseFS(commonTemplateFiles, "templates/common/"+dependency))
		}
		e.templates[name] = template.Must(tpl.ParseFS(viewTemplateFiles, "templates/views/"+name))
	}

	// Sanity check to ensure that all templates are correctly declared in `templates`.
	if entries, err := viewTemplateFiles.ReadDir("templates/views"); err == nil {
		for _, entry := range entries {
			if _, ok := e.templates[entry.Name()]; !ok {
				panic("Template " + entry.Name() + " isn't declared in ParseTemplates")
			}
		}
	} else {
		panic("Unable to read all embedded views templates")
	}
}

// Render process a template.
func (e *Engine) Render(name string, data map[string]any) []byte {
	tpl, ok := e.templates[name]
	if !ok {
		panic("The template " + name + " does not exists.")
	}

	// Publish immutable per-view/language templates. Request handlers never
	// mutate their function maps, preserving concurrent locale isolation.
	key := struct{ view, language string }{name, data["language"].(string)}
	if cached, found := e.localized.Load(key); found {
		tpl = cached.(*template.Template)
	} else {
		printer := locale.NewPrinter(key.language)
		localized := template.Must(tpl.Clone())
		localized.Funcs(template.FuncMap{
			"elapsed": func(timezone string, t time.Time) string {
				return elapsedTime(printer, timezone, t)
			},
			"dayGroup": func(timezone string, t time.Time) string {
				return localizedDayGroup(printer, timezone, t)
			},
			"entryDateline": func(timezoneName string, t time.Time) string {
				return localizedDayGroup(printer, timezoneName, t) + " · " + timezone.Convert(timezoneName, t).Format("3:04 PM")
			},
			"t":      printer.Printf,
			"plural": printer.Plural,
		})
		actual, _ := e.localized.LoadOrStore(key, localized)
		tpl = actual.(*template.Template)
	}

	var b bytes.Buffer
	if err := tpl.ExecuteTemplate(&b, "base", data); err != nil {
		panic(err)
	}

	return b.Bytes()
}
