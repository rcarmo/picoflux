// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage // import "miniflux.app/v2/internal/storage"

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"miniflux.app/v2/internal/model"
)

// entryPaginationBuilder is a builder for entry prev/next queries.
type entryPaginationBuilder struct {
	db               *sql.DB
	conditions       []string
	args             []any
	entryID          int64
	order            string
	direction        string
	strictListTie    bool
	strictTieColumns []string
	searchOrdering   string
}

// WithSearchQuery adds full-text search query to the condition.
func (e *entryPaginationBuilder) WithSearchQuery(query string) *entryPaginationBuilder {
	if query != "" {
		argument := len(e.args) + 1
		e.conditions = append(e.conditions,
			fmt.Sprintf("e.id IN (SELECT rowid FROM entries_fts WHERE entries_fts MATCH $%d)", argument),
		)
		e.args = append(e.args, toFTS5Query(query))
		e.searchOrdering = fmt.Sprintf(
			"((SELECT bm25(entries_fts, 10.0, 1.0) FROM entries_fts WHERE entries_fts.rowid = e.id AND entries_fts MATCH $%d) "+
				"+ (julianday('now') - julianday(e.published_at)) * 86400.0 * 0.0000001) ASC",
			argument,
		)
	}

	return e
}

// WithStarred adds starred to the condition.
func (e *entryPaginationBuilder) WithStarred() *entryPaginationBuilder {
	e.conditions = append(e.conditions, "e.starred = 1")

	return e
}

// WithFeedID adds feed_id to the condition.
func (e *entryPaginationBuilder) WithFeedID(feedID int64) *entryPaginationBuilder {
	if feedID != 0 {
		e.conditions = append(e.conditions, "e.feed_id = $"+strconv.Itoa(len(e.args)+1))
		e.args = append(e.args, feedID)
	}

	return e
}

// WithCategoryID adds category_id to the condition.
func (e *entryPaginationBuilder) WithCategoryID(categoryID int64) *entryPaginationBuilder {
	if categoryID != 0 {
		e.conditions = append(e.conditions, "f.category_id = $"+strconv.Itoa(len(e.args)+1))
		e.args = append(e.args, categoryID)
	}

	return e
}

// WithStatus adds status to the condition.
func (e *entryPaginationBuilder) WithStatus(status string) *entryPaginationBuilder {
	if status != "" {
		e.conditions = append(e.conditions, "e.status = $"+strconv.Itoa(len(e.args)+1))
		e.args = append(e.args, status)
	}

	return e
}

// WithStatusOrEntryID adds a status condition that always includes a specific entry ID.
func (e *entryPaginationBuilder) WithStatusOrEntryID(status string, entryID int64) *entryPaginationBuilder {
	if status == "" {
		return e
	}

	if entryID == 0 {
		e.WithStatus(status)
		return e
	}

	statusArg := len(e.args) + 1
	entryArg := len(e.args) + 2
	e.conditions = append(e.conditions, fmt.Sprintf("(e.status = $%d OR e.id = $%d)", statusArg, entryArg))
	e.args = append(e.args, status, entryID)

	return e
}

func (e *entryPaginationBuilder) WithTags(tags []string) *entryPaginationBuilder {
	if len(tags) > 0 {
		e.conditions = append(e.conditions, fmt.Sprintf(
			"NOT EXISTS (SELECT 1 FROM json_each($%d) needle "+
				"WHERE lower(needle.value) NOT IN (SELECT lower(value) FROM json_each(e.tags)))",
			len(e.args)+1,
		))
		e.args = append(e.args, jsonStringArray(tags))
	}

	return e
}

// WithStrictListOrder uses the list query's direction and ID tie-breaker.
// Callers opt Reeder routes in while legacy routes retain their historical
// created_at and descending-ID behavior.
func (e *entryPaginationBuilder) WithStrictListOrder(enabled ...bool) *entryPaginationBuilder {
	e.strictListTie = len(enabled) == 0 || enabled[0]
	return e
}

// WithStrictTieBreakers adds list columns before the final ID tie-breaker.
func (e *entryPaginationBuilder) WithStrictTieBreakers(columns ...string) *entryPaginationBuilder {
	for _, column := range columns {
		e.strictTieColumns = append(e.strictTieColumns, quoteIdentifier(column))
	}
	return e
}

// WithGloballyVisible adds global visibility to the condition.
func (e *entryPaginationBuilder) WithGloballyVisible() *entryPaginationBuilder {
	e.conditions = append(e.conditions, "c.hide_globally = 0")
	e.conditions = append(e.conditions, "f.hide_globally = 0")

	return e
}

// Entries returns previous and next entries.
func (e *entryPaginationBuilder) Entries() (*model.Entry, *model.Entry, error) {
	tx, err := e.db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin transaction for entry pagination: %v", err)
	}

	prevID, nextID, err := e.getPrevNextID(tx)
	if err != nil {
		tx.Rollback()
		return nil, nil, err
	}

	prevEntry, err := e.getEntry(tx, prevID)
	if err != nil {
		tx.Rollback()
		return nil, nil, err
	}

	nextEntry, err := e.getEntry(tx, nextID)
	if err != nil {
		tx.Rollback()
		return nil, nil, err
	}

	tx.Commit()

	if !e.strictListTie && e.direction == "desc" {
		return nextEntry, prevEntry, nil
	}
	return prevEntry, nextEntry, nil
}

func (e *entryPaginationBuilder) getPrevNextID(tx *sql.Tx) (prevID int64, nextID int64, err error) {
	direction := "ASC"
	if e.strictListTie && strings.EqualFold(e.direction, "desc") {
		direction = "DESC"
	}

	cte := `
		WITH entry_pagination AS (
			SELECT
				e.id,
				lag(e.id) over (order by %[4]s) as prev_id,
				lead(e.id) over (order by %[4]s) as next_id
			FROM entries AS e
			JOIN feeds AS f ON f.id=e.feed_id
			JOIN categories c ON c.id = f.category_id
			WHERE %[2]s
			ORDER BY %[4]s
		)
		SELECT prev_id, next_id FROM entry_pagination AS ep WHERE %[3]s;
	`

	subCondition := strings.Join(e.conditions, " AND ")
	finalCondition := "ep.id = $" + strconv.Itoa(len(e.args)+1)
	ordering := fmt.Sprintf("e.%s asc, e.created_at asc, e.id desc", e.order)
	if e.strictListTie {
		parts := make([]string, 0, len(e.strictTieColumns)+3)
		if e.searchOrdering != "" {
			parts = append(parts, e.searchOrdering)
		}
		parts = append(parts, fmt.Sprintf("e.%s %s", e.order, direction))
		for _, column := range e.strictTieColumns {
			parts = append(parts, fmt.Sprintf("e.%s %s", column, direction))
		}
		parts = append(parts, fmt.Sprintf("e.id %s", direction))
		ordering = strings.Join(parts, ", ")
	}
	query := fmt.Sprintf(cte, e.order, subCondition, finalCondition, ordering)
	e.args = append(e.args, e.entryID)

	var pID, nID sql.NullInt64
	err = tx.QueryRow(query, e.args...).Scan(&pID, &nID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, 0, nil
	case err != nil:
		return 0, 0, fmt.Errorf("entry pagination: %v", err)
	}

	if pID.Valid {
		prevID = pID.Int64
	}

	if nID.Valid {
		nextID = nID.Int64
	}

	return prevID, nextID, nil
}

func (e *entryPaginationBuilder) getEntry(tx *sql.Tx, entryID int64) (*model.Entry, error) {
	var entry model.Entry

	err := tx.QueryRow(`SELECT id, title FROM entries WHERE id = $1`, entryID).Scan(
		&entry.ID,
		&entry.Title,
	)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("fetching sibling entry: %v", err)
	}

	return &entry, nil
}

// NewEntryPaginationBuilder returns a new EntryPaginationBuilder.
func (s *Storage) NewEntryPaginationBuilder(userID, entryID int64, order, direction string) *entryPaginationBuilder {
	return &entryPaginationBuilder{
		db:         s.db,
		args:       []any{userID},
		conditions: []string{"e.user_id = $1"},
		entryID:    entryID,
		order:      quoteIdentifier(order),
		direction:  direction,
	}
}
