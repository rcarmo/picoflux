// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui // import "miniflux.app/v2/internal/ui"

import (
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/ui/view"
)

func (h *handler) showAPIKeysPage(w http.ResponseWriter, r *http.Request) {
	user, err := h.store.UserByID(request.UserID(r))
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	h.renderAPIKeysPage(w, r, user, nil)
}

// renderAPIKeysPage optionally shows a newly-created token in this response only.
func (h *handler) renderAPIKeysPage(w http.ResponseWriter, r *http.Request, user *model.User, createdAPIKey *model.APIKey) {
	apiKeys, err := h.store.APIKeys(user.ID)
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	view := view.NewWithStore(h.tpl, r, h.store)
	view.Set("apiKeys", apiKeys)
	view.Set("createdAPIKey", createdAPIKey)
	view.Set("menu", "settings")
	view.Set("user", user)
	navMetadata, _ := h.store.GetNavMetadata(user.ID)
	view.Set("countUnread", navMetadata.CountUnread)
	view.Set("countErrorFeeds", navMetadata.CountErrorFeeds)

	response.HTML(w, r, view.Render("api_keys"))
}
