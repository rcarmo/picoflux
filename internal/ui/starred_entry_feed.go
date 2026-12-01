// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/ui/view"
)

func (h *handler) showStarredFeedEntryPage(w http.ResponseWriter, r *http.Request) {
	user, err := h.store.UserByID(request.UserID(r))
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	feedID := request.RouteInt64Param(r, "feedID")
	entryID := request.RouteInt64Param(r, "entryID")
	if feedID <= 0 || entryID <= 0 {
		response.HTMLNotFound(w, r)
		return
	}
	entry, err := h.store.NewEntryQueryBuilder(user.ID).
		WithFeedID(feedID).
		WithEntryIDs(entryID).
		GetEntry()
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}
	if entry == nil {
		response.HTMLNotFound(w, r)
		return
	}

	if entry.ShouldMarkAsReadOnView(user) {
		if err := h.store.SetEntriesStatus(user.ID, []int64{entry.ID}, model.EntryStatusRead); err != nil {
			response.HTMLServerError(w, r, err)
			return
		}
		entry.Status = model.EntryStatusRead
	}
	if user.AlwaysOpenExternalLinks {
		response.HTMLRedirect(w, r, entry.URL)
		return
	}

	prevEntry, nextEntry, err := h.store.NewEntryPaginationBuilder(user.ID, entry.ID, user.EntryOrder, user.EntryDirection).
		WithStrictListOrder().
		WithFeedID(feedID).
		WithStarred().
		Entries()
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	var prevEntryRoute, nextEntryRoute string
	if prevEntry != nil {
		prevEntryRoute = h.routePath("/starred/feed/%d/entry/%d", feedID, prevEntry.ID)
	}
	if nextEntry != nil {
		nextEntryRoute = h.routePath("/starred/feed/%d/entry/%d", feedID, nextEntry.ID)
	}

	view := view.NewWithStore(h.tpl, r, h.store)
	view.Set("entry", entry)
	view.Set("prevEntry", prevEntry)
	view.Set("nextEntry", nextEntry)
	view.Set("prevEntryRoute", prevEntryRoute)
	view.Set("nextEntryRoute", nextEntryRoute)
	view.Set("menu", "feeds")
	view.Set("user", user)
	navMetadata, _ := h.store.GetNavMetadata(user.ID)
	view.Set("countUnread", navMetadata.CountUnread)
	view.Set("countErrorFeeds", navMetadata.CountErrorFeeds)
	view.Set("hasSaveEntry", navMetadata.HasSaveEntry)

	response.HTML(w, r, view.Render("entry"))
}
