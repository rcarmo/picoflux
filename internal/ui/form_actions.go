// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"
	"strings"

	"miniflux.app/v2/internal/http/response"
)

func isBrowserFormRequest(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") ||
		strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
}

func redirectBrowserAction(w http.ResponseWriter, r *http.Request, fallback string) {
	target := r.FormValue("redirect_url")
	if target == "" {
		target = fallback
	}
	response.HTMLRedirect(w, r, target)
}
