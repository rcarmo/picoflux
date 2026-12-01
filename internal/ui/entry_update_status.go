// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui // import "miniflux.app/v2/internal/ui"

import (
	json_parser "encoding/json"
	"net/http"
	"strconv"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/validator"
)

func (h *handler) updateEntriesStatus(w http.ResponseWriter, r *http.Request) {
	var entriesStatusUpdateRequest model.EntriesStatusUpdateRequest
	browserForm := isBrowserFormRequest(r)
	if browserForm {
		if err := r.ParseForm(); err != nil {
			response.HTMLBadRequest(w, r, err)
			return
		}
		for _, rawID := range r.Form["entry_ids"] {
			id, _ := strconv.ParseInt(rawID, 10, 64)
			if id > 0 {
				entriesStatusUpdateRequest.EntryIDs = append(entriesStatusUpdateRequest.EntryIDs, id)
			}
		}
		entriesStatusUpdateRequest.Status = r.FormValue("status")
	} else if err := json_parser.NewDecoder(r.Body).Decode(&entriesStatusUpdateRequest); err != nil {
		response.JSONBadRequest(w, r, err)
		return
	}

	if err := validator.ValidateEntriesStatusUpdateRequest(&entriesStatusUpdateRequest); err != nil {
		response.JSONBadRequest(w, r, err)
		return
	}

	count, err := h.store.SetEntriesStatusAndCountVisible(request.UserID(r), entriesStatusUpdateRequest.EntryIDs, entriesStatusUpdateRequest.Status)
	if err != nil {
		response.JSONServerError(w, r, err)
		return
	}

	if browserForm {
		redirectBrowserAction(w, r, "/")
		return
	}
	response.JSON(w, r, count)
}
