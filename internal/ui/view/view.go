// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package view // import "miniflux.app/v2/internal/ui/view"

import (
	"net/http"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/template"
	"miniflux.app/v2/internal/ui/static"
)

// view wraps template argument building.
type view struct {
	tpl    *template.Engine
	r      *http.Request
	params map[string]any
	store  *storage.Storage
	layout *reederLayout
}

// Set adds a new template argument.
func (v *view) Set(param string, value any) *view {
	v.params[param] = value
	return v
}

// Render executes the template with arguments.
func (v *view) Render(template string) []byte {
	if v.store != nil && v.layout != nil {
		if user, ok := v.params["user"].(*model.User); ok {
			prepareReederEntryList(v, user, v.store, *v.layout)
		}
	}
	return v.tpl.Render(template+".html", v.params)
}

// NewPublic returns a public view without reading or publishing session state.
// Its fixed defaults keep cacheable responses independent of signed-in viewers.
func NewPublic(tpl *template.Engine, r *http.Request) *view {
	const language = "en_US"
	const theme = "system_serif"
	return &view{tpl: tpl, r: r, params: map[string]any{
		"menu":                "",
		"csrf":                "",
		"flashSuccessMessage": "",
		"flashErrorMessage":   "",
		"theme":               theme,
		"language":            language,
		"theme_checksum":      static.StylesheetBundles[theme+".css"].Checksum,
		"app_js_checksum":     static.JavascriptBundles["app.js"].Checksum,
		"sw_js_checksum":      static.JavascriptBundles["service-worker.js"].Checksum,
		"webAuthnEnabled":     false,
	}}
}

// New returns a new view with default parameters.
func New(tpl *template.Engine, r *http.Request) *view {
	webSession := request.WebSession(r)
	theme := webSession.Theme()
	flashSuccessMessage, flashErrorMessage := webSession.ConsumeMessages()
	return &view{tpl: tpl, r: r, params: map[string]any{
		"menu":                "",
		"csrf":                webSession.CSRF(),
		"flashSuccessMessage": flashSuccessMessage,
		"flashErrorMessage":   flashErrorMessage,
		"theme":               theme,
		"language":            webSession.Language(),
		"theme_checksum":      static.StylesheetBundles[theme+".css"].Checksum,
		"app_js_checksum":     static.JavascriptBundles["app.js"].Checksum,
		"sw_js_checksum":      static.JavascriptBundles["service-worker.js"].Checksum,
		"webAuthnEnabled":     config.Opts.WebAuthn(),
	}}
}
