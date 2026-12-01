// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"
	"net/url"
	"strings"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/response"
)

func isBrowserFormRequest(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") ||
		strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
}

func redirectBrowserAction(w http.ResponseWriter, r *http.Request, fallback string) {
	target := r.FormValue("redirect_url")
	if !validLocalRedirect(target) {
		target = fallback
	}
	response.HTMLRedirect(w, r, target)
}

func validLocalRedirect(target string) bool {
	if target == "" || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.Contains(target, "\\") {
		return false
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.IsAbs() || parsed.Host != "" {
		return false
	}
	basePath := strings.TrimSuffix(config.Opts.BasePath(), "/")
	return basePath == "" || parsed.Path == basePath || strings.HasPrefix(parsed.Path, basePath+"/")
}
