// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package view

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	uiTemplate "miniflux.app/v2/internal/template"
)

var (
	feedScopePattern     = regexp.MustCompile(`^/(?:starred/|unread/)?feed/(\d+)/(?:entries(?:/(?:all|starred))?|entry/\d+)$`)
	categoryScopePattern = regexp.MustCompile(`^/(?:starred/|unread/)?category/(\d+)/(?:entries(?:/(?:all|starred))?|entry/\d+)$`)
	entryIDPattern       = regexp.MustCompile(`/entry/(\d+)$`)
)

type reederLayout struct {
	view          string
	list          bool
	filter        string
	scope         string
	scopeType     string
	scopeID       int64
	listURL       string
	entryPrefix   string
	unreadURL     string
	starredURL    string
	allURL        string
	markAllURL    string
	searchURL     string
	selectedEntry int64
}

func reederTagSegment(r *http.Request) (escaped, decoded string) {
	escapedPath := r.URL.EscapedPath()
	if !strings.HasPrefix(escapedPath, "/tags/") {
		return "", ""
	}
	rest := strings.TrimPrefix(escapedPath, "/tags/")
	end := len(rest)
	if index := strings.Index(rest, "/entries/"); index >= 0 && index < end {
		end = index
	}
	if index := strings.Index(rest, "/entry/"); index >= 0 && index < end {
		end = index
	}
	escaped = rest[:end]
	decoded, _ = url.PathUnescape(escaped)
	return escaped, decoded
}

func reederLayoutForRequest(r *http.Request) reederLayout {
	path := r.URL.Path
	layout := reederLayout{view: "article", filter: "unread", scope: "all", scopeType: "all", unreadURL: "/unread", starredURL: "/starred", allURL: "/entries/all", markAllURL: "/mark-all-as-read", searchURL: "/search"}

	switch {
	case path == "/sources":
		layout.view = "sources"
		layout.list = true
	case path == "/unread" || path == "/starred" || path == "/entries/all" || path == "/history":
		layout.view = "list"
		layout.list = true
	case strings.HasPrefix(path, "/feed/") && strings.Contains(path, "/entries"):
		layout.list = true
		layout.view = "list"
	case strings.HasPrefix(path, "/category/") && strings.Contains(path, "/entries"):
		layout.list = true
		layout.view = "list"
	case path == "/search" || (strings.HasPrefix(path, "/tags/") && strings.Contains(path, "/entries/")):
		layout.list = true
		layout.view = "list"
	}

	if match := entryIDPattern.FindStringSubmatch(path); len(match) == 2 {
		layout.selectedEntry, _ = strconv.ParseInt(match[1], 10, 64)
	}
	if layout.selectedEntry == 0 {
		layout.selectedEntry, _ = strconv.ParseInt(r.PathValue("entryID"), 10, 64)
	}
	if layout.selectedEntry > 0 {
		layout.view = "article"
		layout.list = true
	}

	if match := feedScopePattern.FindStringSubmatch(path); len(match) == 2 {
		layout.scopeType = "feed"
		layout.scopeID, _ = strconv.ParseInt(match[1], 10, 64)
		layout.scope = "feed:" + match[1]
		layout.unreadURL = "/feed/" + match[1] + "/entries"
		layout.starredURL = "/feed/" + match[1] + "/entries/starred"
		layout.allURL = "/feed/" + match[1] + "/entries/all"
		layout.markAllURL = "/feed/" + match[1] + "/mark-all-as-read"
	}
	if match := categoryScopePattern.FindStringSubmatch(path); len(match) == 2 {
		layout.scopeType = "category"
		layout.scopeID, _ = strconv.ParseInt(match[1], 10, 64)
		layout.scope = "category:" + match[1]
		layout.unreadURL = "/category/" + match[1] + "/entries"
		layout.starredURL = "/category/" + match[1] + "/entries/starred"
		layout.allURL = "/category/" + match[1] + "/entries/all"
		layout.markAllURL = "/category/" + match[1] + "/mark-all-as-read"
	}

	switch {
	case strings.HasPrefix(path, "/unread"):
		layout.filter = "unread"
	case strings.HasPrefix(path, "/starred") || strings.HasSuffix(path, "/entries/starred"):
		layout.filter = "starred"
	case path == "/history" || strings.HasPrefix(path, "/history/entry/"):
		layout.filter = "history"
		layout.listURL = "/history"
		layout.markAllURL = ""
	case path == "/entries/all" || strings.HasPrefix(path, "/entries/all/entry/") || strings.HasSuffix(path, "/entries/all") || strings.HasSuffix(path, "/entry/"+r.PathValue("entryID")) && layout.scopeType != "all":
		layout.filter = "all"
	case path == "/search" || strings.HasPrefix(path, "/search/entry/"):
		layout.filter = "all"
		if r.URL.Query().Get("unread") == "1" {
			layout.filter = "unread"
		}
		query := url.Values{"q": {r.URL.Query().Get("q")}}
		allQuery := "/search?" + query.Encode()
		query.Set("unread", "1")
		layout.unreadURL = "/search?" + query.Encode()
		layout.starredURL = ""
		layout.allURL = allQuery
		layout.listURL = layout.unreadURL
		if layout.filter == "all" {
			layout.listURL = layout.allURL
		}
		layout.markAllURL = ""
	case strings.HasPrefix(path, "/tags/"):
		layout.filter = "all"
		layout.unreadURL = ""
		layout.starredURL = ""
		layout.markAllURL = ""
		escaped, _ := reederTagSegment(r)
		layout.allURL = "/tags/" + escaped + "/entries/all"
	case strings.HasPrefix(path, "/share/"):
		layout.filter = "all"
		layout.unreadURL = ""
		layout.starredURL = ""
		layout.markAllURL = ""
		layout.listURL = ""
	}

	switch layout.scopeType {
	case "feed":
		if layout.filter == "starred" {
			layout.entryPrefix = "/starred/feed/" + strconv.FormatInt(layout.scopeID, 10) + "/entry/"
		} else if layout.filter == "unread" {
			layout.entryPrefix = "/unread/feed/" + strconv.FormatInt(layout.scopeID, 10) + "/entry/"
		} else {
			layout.entryPrefix = "/feed/" + strconv.FormatInt(layout.scopeID, 10) + "/entry/"
		}
	case "category":
		if layout.filter == "starred" {
			layout.entryPrefix = "/starred/category/" + strconv.FormatInt(layout.scopeID, 10) + "/entry/"
		} else if layout.filter == "unread" {
			layout.entryPrefix = "/unread/category/" + strconv.FormatInt(layout.scopeID, 10) + "/entry/"
		} else {
			layout.entryPrefix = "/category/" + strconv.FormatInt(layout.scopeID, 10) + "/entry/"
		}
	default:
		switch {
		case strings.HasPrefix(path, "/history"):
			layout.entryPrefix = "/history/entry/"
			layout.listURL = "/history"
		case strings.HasPrefix(path, "/search"):
			layout.entryPrefix = "/search/entry/"
			if layout.filter == "unread" {
				layout.listURL = layout.unreadURL
			} else {
				layout.listURL = layout.allURL
			}
		case strings.HasPrefix(path, "/tags/"):
			escaped, _ := reederTagSegment(r)
			layout.entryPrefix = "/tags/" + escaped + "/entry/"
			layout.listURL = layout.allURL
		case layout.filter == "starred":
			layout.entryPrefix = "/starred/entry/"
		case layout.filter == "all":
			layout.entryPrefix = "/entries/all/entry/"
		default:
			layout.entryPrefix = "/unread/entry/"
		}
	}

	if layout.listURL == "" {
		switch layout.filter {
		case "history":
			layout.listURL = "/history"
		case "starred":
			layout.listURL = layout.starredURL
		case "all":
			layout.listURL = layout.allURL
		default:
			layout.listURL = layout.unreadURL
		}
	}
	return layout
}

// NewWithStore enriches a Reeder render with server-side source data while
// preserving the original construction path for every other theme.
type reederPagination struct {
	Route       string
	SearchQuery string
	UnreadOnly  bool
	Total       int
	Offset      int
	NextOffset  int
	LastOffset  int
	PrevOffset  int
	FirstOffset int
	ShowNext    bool
	ShowLast    bool
	ShowFirst   bool
	ShowPrev    bool
}

func prepareReederEntryList(v *view, user *model.User, store *storage.Storage, layout reederLayout) {
	panes, _ := reederPanes(v.r)
	if panes != "all" && !slices.Contains(strings.Split(panes, ","), "list") {
		return
	}
	if layout.selectedEntry == 0 {
		return
	}
	r := v.r
	build := func() *storage.EntryQueryBuilder {
		builder := store.NewEntryQueryBuilder(user.ID)
		switch layout.scopeType {
		case "feed":
			builder.WithFeedID(layout.scopeID)
		case "category":
			builder.WithCategoryID(layout.scopeID)
		}
		switch layout.filter {
		case "starred":
			builder.WithStarred(true)
		case "history":
			builder.WithStatuses(model.EntryStatusRead)
		case "unread":
			builder.WithStatusOrEntryID(model.EntryStatusUnread, layout.selectedEntry)
			if layout.scopeType == "all" {
				builder.WithGloballyVisible()
			}
		}
		if strings.HasPrefix(r.URL.Path, "/search") {
			builder.WithSearchQuery(r.URL.Query().Get("q"))
		}
		if strings.HasPrefix(r.URL.Path, "/tags/") {
			_, tag := reederTagSegment(r)
			if tag != "" {
				builder.WithTags(tag)
			}
		}
		if strings.HasPrefix(r.URL.Path, "/history/") {
			builder.WithStatuses(model.EntryStatusRead).WithSorting("changed_at", "DESC").WithSorting("published_at", "DESC").WithSorting("id", "DESC")
		} else {
			builder.WithSorting(user.EntryOrder, user.EntryDirection).WithSorting("id", user.EntryDirection)
		}
		return builder
	}

	position, total, err := build().EntryPositionAndCount(layout.selectedEntry)
	if err != nil || position < 1 {
		return
	}
	offset := ((position - 1) / user.EntriesPerPage) * user.EntriesPerPage
	entries, err := build().WithOffset(offset).WithLimit(user.EntriesPerPage).WithContentPrefix(4096).WithEnclosures().GetEntries()
	if err != nil || len(entries) == 0 {
		return
	}
	v.params["entries"] = entries
	listURL := withOffset(layout.listURL, offset)
	v.params["pagination"] = makeReederPagination(layout.listURL, total, offset, user.EntriesPerPage)
	v.params["reederListURL"] = listURL
}

func withOffset(rawURL string, offset int) string {
	if offset <= 0 || rawURL == "" {
		return rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	query := parsed.Query()
	query.Set("offset", strconv.Itoa(offset))
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func makeReederPagination(route string, total, offset, limit int) reederPagination {
	last := (total / limit) * limit
	if last == total {
		last -= limit
	}
	if last < 0 {
		last = 0
	}
	p := reederPagination{
		Route: route, Total: total, Offset: offset, LastOffset: last,
		ShowNext: total-offset > limit,
		ShowPrev: offset > 0,
	}
	p.ShowLast = p.ShowNext
	p.ShowFirst = p.ShowPrev
	if p.ShowNext {
		p.NextOffset = offset + limit
	}
	if p.ShowPrev {
		p.PrevOffset = offset - limit
	}
	return p
}

func reederPanes(r *http.Request) (string, bool) {
	raw := r.Header.Get("X-Reeder-Panes")
	if raw == "" || raw == "all" {
		return "all", true
	}
	allowed := map[string]bool{"sources": true, "list": true, "article": true}
	parts := strings.Split(raw, ",")
	valid := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if allowed[part] {
			valid = append(valid, part)
		}
	}
	if len(valid) == 0 {
		return "all", true
	}
	includeSources := slices.Contains(valid, "sources")
	return strings.Join(valid, ","), includeSources
}

func NewWithStore(tpl *uiTemplate.Engine, r *http.Request, store *storage.Storage) *view {
	v := New(tpl, r)
	if v.params["theme"] != "reeder" || store == nil {
		return v
	}
	v.params["entries"] = model.Entries{}
	panes, includeSources := reederPanes(r)
	v.params["reederPanes"] = panes
	layout := reederLayoutForRequest(r)
	if includeSources {
		if sources, err := store.ReederSources(request.UserID(r)); err == nil {
			sources.Filter = layout.filter
			sources.Scope = layout.scope
			sources.ScopeType = layout.scopeType
			sources.ScopeID = layout.scopeID
			v.params["reederSources"] = sources
		}
	}
	v.params["reederView"] = layout.view
	v.params["reederList"] = layout.list
	v.params["reederFilter"] = layout.filter
	v.params["reederListURL"] = layout.listURL
	v.params["reederEntryPrefix"] = layout.entryPrefix
	v.params["reederUnreadURL"] = layout.unreadURL
	v.params["reederStarredURL"] = layout.starredURL
	v.params["reederAllURL"] = layout.allURL
	v.params["reederMarkAllURL"] = layout.markAllURL
	v.params["reederSearchURL"] = layout.searchURL
	v.params["reederSelectedEntryID"] = layout.selectedEntry
	version, present := request.ReederListVersion(r)
	if !present {
		version = store.ReederListVersion()
	}
	v.params["reederListValidator"] = store.ReederListValidator(version, request.UserID(r), v.params["language"].(string), layout.filter, layout.scope)
	v.store = store
	v.layout = &layout
	return v
}
