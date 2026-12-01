// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
)

func (h *handler) showReederSourcesPage(w http.ResponseWriter, r *http.Request) {
	if request.WebSession(r).Theme() != "reeder" {
		response.HTMLRedirect(w, r, h.routePath("/unread"))
		return
	}
	h.showUnreadPage(w, r)
}
