// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package model

// ReederSourceCounts contains the three counts shown for a source.
type ReederSourceCounts struct {
	Unread  int
	Starred int
	Total   int
}

// ReederFeed is the compact feed data rendered in the Reeder source list.
type ReederFeed struct {
	ID             int64
	CategoryID     int64
	Title          string
	IconID         int64
	ExternalIconID string
	ParsingError   bool
	Unread         int
	Starred        int
	History        int
	Total          int
}

// Count returns the count matching filter.
func (f ReederFeed) Count(filter string) int {
	switch filter {
	case "starred":
		return f.Starred
	case "all":
		return f.Total
	case "history":
		return f.History
	default:
		return f.Unread
	}
}

// VisibleIn keeps feeds with matching entries and the active feed in the sidebar.
func (f ReederFeed) VisibleIn(filter, scopeType string, scopeID int64) bool {
	return f.Count(filter) > 0 || (scopeType == "feed" && scopeID == f.ID)
}

// ReederCategory is a category and its nested feeds.
type ReederCategory struct {
	ID      int64
	Title   string
	Unread  int
	Starred int
	History int
	Total   int
	Feeds   []ReederFeed
}

// Count returns the count matching filter.
func (c ReederCategory) Count(filter string) int {
	switch filter {
	case "starred":
		return c.Starred
	case "all":
		return c.Total
	case "history":
		return c.History
	default:
		return c.Unread
	}
}

// ReederSources is the complete source data needed by the future sidebar.
type ReederSources struct {
	Filter     string
	Scope      string
	ScopeType  string
	ScopeID    int64
	Unread     int
	Starred    int
	History    int
	Total      int
	Categories []ReederCategory
	Feeds      []ReederFeed
}

// Count returns the global count matching filter.
func (s ReederSources) Count(filter string) int {
	switch filter {
	case "starred":
		return s.Starred
	case "all":
		return s.Total
	case "history":
		return s.History
	default:
		return s.Unread
	}
}
