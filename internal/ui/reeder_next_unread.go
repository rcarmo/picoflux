// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
)

func (h *handler) showReederNextUnread(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !request.IsAuthenticated(r) {
		response.JSONUnauthorized(w, r)
		return
	}

	_, scope, scopeID, err := parseReederSourcesScope(request.QueryStringParam(r, "scope", "all"))
	if err != nil {
		response.JSONBadRequest(w, r, err)
		return
	}
	anchorID := request.QueryInt64Param(r, "entry_id", 0)
	user, err := h.store.UserByID(request.UserID(r))
	if err != nil {
		response.JSONServerError(w, r, err)
		return
	}

	articleURL := func(entryID int64) string {
		switch scope {
		case "feed":
			return h.routePath("/unread/feed/%d/entry/%d", scopeID, entryID)
		case "category":
			return h.routePath("/unread/category/%d/entry/%d", scopeID, entryID)
		default:
			return h.routePath("/unread/entry/%d", entryID)
		}
	}
	answer := func(url string) { response.JSON(w, r, map[string]string{"url": url}) }

	if anchorID > 0 {
		// Include the anchor in the ordering even when opening it marked it read.
		// Only its neighbours must be unread; the lookup never writes status.
		builder := h.store.NewEntryPaginationBuilder(user.ID, anchorID, user.EntryOrder, user.EntryDirection).
			WithStrictListOrder().WithStatusOrEntryID(model.EntryStatusUnread, anchorID)
		switch scope {
		case "feed":
			builder.WithFeedID(scopeID)
		case "category":
			builder.WithCategoryID(scopeID)
		default:
			builder.WithGloballyVisible()
		}
		_, next, err := builder.Entries()
		if err != nil {
			response.JSONServerError(w, r, err)
			return
		}
		if next != nil {
			answer(articleURL(next.ID))
			return
		}
	}

	firstUnread := func(inScope bool) (*model.Entry, error) {
		// At most one of the first two unread entries is the anchor.
		builder := h.store.NewEntryQueryBuilder(user.ID).WithStatuses(model.EntryStatusUnread).
			WithSorting(user.EntryOrder, user.EntryDirection).WithSorting("id", user.EntryDirection).
			WithoutContent().WithLimit(2)
		switch {
		case inScope && scope == "feed":
			builder.WithFeedID(scopeID)
		case inScope && scope == "category":
			builder.WithCategoryID(scopeID)
		default:
			builder.WithGloballyVisible()
		}
		entries, err := builder.GetEntries()
		for _, entry := range entries {
			if entry.ID != anchorID {
				return entry, err
			}
		}
		return nil, err
	}

	// Wrap within the current scope before leaving it: there can be unread
	// entries above the anchor, for example after opening from All Items.
	entry, err := firstUnread(true)
	if err != nil {
		response.JSONServerError(w, r, err)
		return
	}
	if entry != nil {
		answer(articleURL(entry.ID))
		return
	}

	if scope != "all" {
		entry, err = firstUnread(false)
		if err != nil {
			response.JSONServerError(w, r, err)
			return
		}
		if entry != nil {
			answer(h.routePath("/unread/feed/%d/entry/%d", entry.FeedID, entry.ID))
			return
		}
	}
	answer("")
}
