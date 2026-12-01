// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"database/sql"
	"fmt"
	"time"

	"miniflux.app/v2/internal/model"
)

const reederSourcesCacheTTL = 2 * time.Second
const reederSourcesCacheLimit = 64

type reederSourcesCacheEntry struct {
	expires time.Time
	data    *model.ReederSources
}

func cloneReederSources(source *model.ReederSources) *model.ReederSources {
	if source == nil {
		return nil
	}
	clone := *source
	clone.Categories = append([]model.ReederCategory(nil), source.Categories...)
	for i := range clone.Categories {
		clone.Categories[i].Feeds = append([]model.ReederFeed(nil), source.Categories[i].Feeds...)
	}
	clone.Feeds = append([]model.ReederFeed(nil), source.Feeds...)
	return &clone
}

// InvalidateReederSources discards the per-user sidebar aggregate after a write.
func (s *Storage) InvalidateReederSources(userID int64) {
	s.reederSourcesMu.Lock()
	s.reederSourcesEpoch++
	if userID > 0 {
		delete(s.reederSourcesCache, userID)
		s.reederSourcesVersions[userID]++
		if len(s.reederSourcesVersions) > reederSourcesCacheLimit {
			for id := range s.reederSourcesVersions {
				delete(s.reederSourcesVersions, id)
				break
			}
		}
	} else {
		clear(s.reederSourcesCache)
		clear(s.reederSourcesVersions)
	}
	s.reederSourcesMu.Unlock()
}

// ReederSourcesScopeExists performs the cheap ownership check needed before a
// conditional sidebar response can be authorized.
func (s *Storage) ReederSourcesScopeExists(userID int64, scopeType string, scopeID int64) (bool, error) {
	var exists bool
	var err error
	switch scopeType {
	case "category":
		err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM categories WHERE id = $1 AND user_id = $2)`, scopeID, userID).Scan(&exists)
	case "feed":
		err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM feeds WHERE id = $1 AND user_id = $2)`, scopeID, userID).Scan(&exists)
	default:
		return false, fmt.Errorf("store: invalid Reeder source scope type %q", scopeType)
	}
	if err != nil {
		return false, fmt.Errorf("store: unable to authorize Reeder source scope: %w", err)
	}
	return exists, nil
}

// ReederListValidator formats a validator with a process boot namespace and the
// authenticated representation identity.
func (s *Storage) ReederListValidator(version uint64, userID int64, language, filter, scope string) string {
	return fmt.Sprintf(`reeder:%s:%d:%d:%s:%s:%s`, s.reederValidatorNonce, version, userID, language, filter, scope)
}

// ReederListVersion returns a monotonic validator token for data that can alter
// a Reeder list. The global epoch also changes when a user-specific mutation is
// recorded, which makes the token conservative across process-wide writes.
func (s *Storage) ReederListVersion() uint64 {
	s.reederSourcesMu.Lock()
	defer s.reederSourcesMu.Unlock()
	return s.reederSourcesEpoch
}

// ReederSources returns categories and feeds with all sidebar counters. A short
// process-local cache avoids repeating the aggregate on every pane navigation;
// all storage mutation paths touching sidebar state explicitly invalidate it.
func (s *Storage) ReederSources(userID int64) (*model.ReederSources, error) {
	now := time.Now()
	s.reederSourcesMu.Lock()
	epoch := s.reederSourcesEpoch
	version := s.reederSourcesVersions[userID]
	if cached, ok := s.reederSourcesCache[userID]; ok && now.Before(cached.expires) {
		clone := cloneReederSources(cached.data)
		s.reederSourcesMu.Unlock()
		return clone, nil
	}
	delete(s.reederSourcesCache, userID)
	s.reederSourcesMu.Unlock()

	sources, err := s.loadReederSources(userID)
	if err != nil {
		return nil, err
	}
	s.publishReederSources(userID, sources, epoch, version, now.Add(reederSourcesCacheTTL))
	return sources, nil
}

func (s *Storage) publishReederSources(userID int64, sources *model.ReederSources, epoch, version uint64, expires time.Time) bool {
	s.reederSourcesMu.Lock()
	defer s.reederSourcesMu.Unlock()
	if s.reederSourcesEpoch != epoch || s.reederSourcesVersions[userID] != version {
		return false
	}
	for len(s.reederSourcesCache) >= reederSourcesCacheLimit && s.reederSourcesCache[userID].data == nil {
		var oldestID int64
		var oldest time.Time
		for id, entry := range s.reederSourcesCache {
			if oldest.IsZero() || entry.expires.Before(oldest) {
				oldestID, oldest = id, entry.expires
			}
		}
		delete(s.reederSourcesCache, oldestID)
	}
	s.reederSourcesCache[userID] = reederSourcesCacheEntry{expires: expires, data: cloneReederSources(sources)}
	return true
}

func (s *Storage) loadReederSources(userID int64) (*model.ReederSources, error) {
	sources := &model.ReederSources{}
	categoryRows, err := s.db.Query(`
		SELECT id, title
		FROM categories
		WHERE user_id = $1
		ORDER BY title, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: unable to fetch Reeder categories: %w", err)
	}

	categoryIndexes := make(map[int64]int)
	for categoryRows.Next() {
		var category model.ReederCategory
		if err := categoryRows.Scan(&category.ID, &category.Title); err != nil {
			categoryRows.Close()
			return nil, fmt.Errorf("store: unable to scan Reeder category: %w", err)
		}
		categoryIndexes[category.ID] = len(sources.Categories)
		sources.Categories = append(sources.Categories, category)
	}
	if err := categoryRows.Err(); err != nil {
		categoryRows.Close()
		return nil, fmt.Errorf("store: unable to iterate Reeder categories: %w", err)
	}
	if err := categoryRows.Close(); err != nil {
		return nil, fmt.Errorf("store: unable to close Reeder categories: %w", err)
	}

	feedRows, err := s.db.Query(`
		SELECT
			f.id,
			f.category_id,
			f.title,
			fi.icon_id,
			i.external_id,
			f.parsing_error_count,
			f.hide_globally,
			c.hide_globally,
			coalesce(sum(CASE WHEN e.status = $2 THEN 1 ELSE 0 END), 0) AS unread_count,
			coalesce(sum(CASE WHEN e.starred = 1 THEN 1 ELSE 0 END), 0) AS starred_count,
			coalesce(sum(CASE WHEN e.status = $3 THEN 1 ELSE 0 END), 0) AS history_count,
			count(e.id) AS total_count
		FROM feeds f
		LEFT JOIN feed_icons fi ON fi.feed_id = f.id
		LEFT JOIN icons i ON i.id = fi.icon_id
		JOIN categories c ON c.id = f.category_id AND c.user_id = f.user_id
		LEFT JOIN entries e ON e.feed_id = f.id AND e.user_id = f.user_id
		WHERE f.user_id = $1
		GROUP BY f.id, f.category_id, f.title, fi.icon_id, i.external_id, f.parsing_error_count, f.hide_globally, c.hide_globally
		ORDER BY f.title, f.id`, userID, model.EntryStatusUnread, model.EntryStatusRead)
	if err != nil {
		return nil, fmt.Errorf("store: unable to fetch Reeder feeds: %w", err)
	}
	defer feedRows.Close()

	for feedRows.Next() {
		var feed model.ReederFeed
		var iconID sql.NullInt64
		var externalIconID sql.NullString
		var parsingErrors int
		var feedHidden, categoryHidden bool
		if err := feedRows.Scan(
			&feed.ID,
			&feed.CategoryID,
			&feed.Title,
			&iconID,
			&externalIconID,
			&parsingErrors,
			&feedHidden,
			&categoryHidden,
			&feed.Unread,
			&feed.Starred,
			&feed.History,
			&feed.Total,
		); err != nil {
			return nil, fmt.Errorf("store: unable to scan Reeder feed: %w", err)
		}
		if iconID.Valid {
			feed.IconID = iconID.Int64
		}
		if externalIconID.Valid {
			feed.ExternalIconID = externalIconID.String
		}
		feed.ParsingError = parsingErrors > 0

		sources.Feeds = append(sources.Feeds, feed)
		if !feedHidden && !categoryHidden {
			sources.Unread += feed.Unread
		}
		sources.Starred += feed.Starred
		sources.History += feed.History
		sources.Total += feed.Total
		if categoryIndex, ok := categoryIndexes[feed.CategoryID]; ok {
			category := &sources.Categories[categoryIndex]
			category.Feeds = append(category.Feeds, feed)
			category.Unread += feed.Unread
			category.Starred += feed.Starred
			category.History += feed.History
			category.Total += feed.Total
		}
	}
	if err := feedRows.Err(); err != nil {
		return nil, fmt.Errorf("store: unable to iterate Reeder feeds: %w", err)
	}

	return sources, nil
}
