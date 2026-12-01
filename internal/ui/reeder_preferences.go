// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"net/http"
	"slices"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
)

func (h *handler) updateReederPreferences(w http.ResponseWriter, r *http.Request) {
	user, err := h.store.UserByID(request.UserID(r))
	if err != nil {
		response.JSONServerError(w, r, err)
		return
	}

	var entryDirection *string
	var markReadOnView *bool
	if raw := r.FormValue("entry_direction"); raw != "" {
		if !slices.Contains([]string{"asc", "desc"}, raw) {
			response.JSONBadRequest(w, r, fmt.Errorf("invalid Reeder preference value"))
			return
		}
		user.EntryDirection = raw
		entryDirection = &raw
	}
	if raw := r.FormValue("mark_read_on_view"); raw != "" {
		switch raw {
		case "on":
			user.MarkReadOnView = true
			markReadOnView = new(bool)
			*markReadOnView = true
		case "off":
			user.MarkReadOnView = false
			markReadOnView = new(bool)
			*markReadOnView = false
		default:
			response.JSONBadRequest(w, r, fmt.Errorf("invalid Reeder preference value"))
			return
		}
	}
	if entryDirection == nil && markReadOnView == nil {
		response.JSONBadRequest(w, r, fmt.Errorf("no Reeder preferences supplied"))
		return
	}
	if err := h.store.UpdateReederPreferences(user.ID, entryDirection, markReadOnView); err != nil {
		response.JSONServerError(w, r, err)
		return
	}
	request.WebSession(r).SetUser(user)
	response.JSON(w, r, map[string]any{"entry_direction": user.EntryDirection, "mark_read_on_view": user.MarkReadOnView})
}
