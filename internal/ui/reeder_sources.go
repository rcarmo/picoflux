// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/ui/view"
)

func parseReederSourcesFilter(raw string) (string, error) {
	if raw == "" {
		return "unread", nil
	}
	switch raw {
	case "unread", "starred", "all", "history":
		return raw, nil
	default:
		return "", fmt.Errorf("invalid Reeder source filter %q", raw)
	}
}

func parseReederSourcesScope(raw string) (scope, scopeType string, scopeID int64, err error) {
	if raw == "" || raw == "all" {
		return "all", "all", 0, nil
	}

	separator := strings.IndexByte(raw, ':')
	if separator <= 0 {
		return "", "", 0, fmt.Errorf("invalid Reeder source scope %q", raw)
	}
	scopeType = raw[:separator]
	if scopeType != "category" && scopeType != "feed" {
		return "", "", 0, fmt.Errorf("invalid Reeder source scope %q", raw)
	}
	scopeID, err = strconv.ParseInt(raw[separator+1:], 10, 64)
	if err != nil || scopeID <= 0 {
		return "", "", 0, fmt.Errorf("invalid Reeder source scope %q", raw)
	}
	return raw, scopeType, scopeID, nil
}

func validateReederSourcesScope(sources *model.ReederSources) bool {
	if sources.ScopeType == "all" {
		return true
	}
	if sources.ScopeType == "category" {
		for _, category := range sources.Categories {
			if category.ID == sources.ScopeID {
				return true
			}
		}
		return false
	}
	for _, feed := range sources.Feeds {
		if feed.ID == sources.ScopeID {
			return true
		}
	}
	return false
}

func (h *handler) showReederSources(w http.ResponseWriter, r *http.Request) {
	if !request.IsAuthenticated(r) {
		response.HTMLRedirect(w, r, loginRedirectURL(h.basePath, r.RequestURI))
		return
	}

	filter, err := parseReederSourcesFilter(request.QueryStringParam(r, "filter", ""))
	if err != nil {
		response.HTMLBadRequest(w, r, err)
		return
	}
	scope, scopeType, scopeID, err := parseReederSourcesScope(request.QueryStringParam(r, "scope", "all"))
	if err != nil {
		response.HTMLBadRequest(w, r, err)
		return
	}

	userID := request.UserID(r)
	if scopeType != "all" {
		owned, err := h.store.ReederSourcesScopeExists(userID, scopeType, scopeID)
		if err != nil {
			response.HTMLServerError(w, r, err)
			return
		}
		if !owned {
			response.HTMLNotFound(w, r)
			return
		}
	}

	version, present := request.ReederListVersion(r)
	if !present {
		version = h.store.ReederListVersion()
	}
	etag := `"` + h.store.ReederListValidator(version, userID, request.WebSession(r).Language(), filter, scope) + `"`
	builder := response.NewBuilder(w, r).
		WithHeader("ETag", etag).
		WithHeader("Cache-Control", "private, no-cache, must-revalidate").
		WithHeader("Vary", "Cookie, Accept-Encoding")
	if response.IfNoneMatch(r.Header.Get("If-None-Match"), etag) {
		builder.WithStatus(http.StatusNotModified).Write()
		return
	}

	sources, err := h.store.ReederSources(userID)
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}
	sources.Filter = filter
	sources.Scope = scope
	sources.ScopeType = scopeType
	sources.ScopeID = scopeID
	if !validateReederSourcesScope(sources) {
		response.HTMLNotFound(w, r)
		return
	}

	view := view.New(h.tpl, r)
	view.Set("sources", sources)
	builder.WithHeader("Content-Type", "text/html; charset=utf-8").
		WithBodyAsBytes(view.Render("reeder_sources")).
		Write()
}
