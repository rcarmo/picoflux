// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui // import "miniflux.app/v2/internal/ui"

import (
	"errors"
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/ui/form"
	"miniflux.app/v2/internal/ui/view"
	"miniflux.app/v2/internal/validator"
)

func (h *handler) saveAPIKey(w http.ResponseWriter, r *http.Request) {
	// A successful response contains the only retrievable copy of the raw API token.
	w.Header().Set("Cache-Control", "private, no-store")
	user, err := h.store.UserByID(request.UserID(r))
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	apiKeyForm := form.NewAPIKeyForm(r)
	apiKeyCreationRequest := &model.APIKeyCreationRequest{
		Description: apiKeyForm.Description,
	}

	if validationErr := validator.ValidateAPIKeyCreation(h.store, user.ID, apiKeyCreationRequest); validationErr != nil {
		view := view.NewWithStore(h.tpl, r, h.store)
		view.Set("form", apiKeyForm)
		view.Set("menu", "settings")
		view.Set("user", user)
		navMetadata, _ := h.store.GetNavMetadata(user.ID)
		view.Set("countUnread", navMetadata.CountUnread)
		view.Set("countErrorFeeds", navMetadata.CountErrorFeeds)
		view.Set("errorMessage", validationErr.Translate(user.Language))
		response.HTML(w, r, view.Render("create_api_key"))
		return
	}

	apiKey, err := h.store.CreateAPIKey(user.ID, apiKeyCreationRequest.Description)
	if errors.Is(err, storage.ErrAPIKeyAlreadyExists) {
		view := view.New(h.tpl, r)
		view.Set("form", apiKeyForm)
		view.Set("menu", "settings")
		view.Set("user", user)
		navMetadata, _ := h.store.GetNavMetadata(user.ID)
		view.Set("countUnread", navMetadata.CountUnread)
		view.Set("countErrorFeeds", navMetadata.CountErrorFeeds)
		view.Set("errorMessage", locale.NewLocalizedError("error.api_key_already_exists").Translate(user.Language))
		response.HTML(w, r, view.Render("create_api_key"))
		return
	}
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	// The raw token is only available in this response; the database stores its digest.
	h.renderAPIKeysPage(w, r, user, apiKey)
}
