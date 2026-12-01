// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui // import "miniflux.app/v2/internal/ui"

import (
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
)

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	if session := request.WebSession(r); session != nil {
		if err := h.store.RemoveUserWebSession(request.UserID(r), session.ID); err != nil {
			response.HTMLServerError(w, r, err)
			return
		}
	}

	expireSessionCookie(w)
	response.HTMLRedirect(w, r, h.routePath("/"))
}
