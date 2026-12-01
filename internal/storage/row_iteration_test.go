// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
)

var errInterruptedRow = errors.New("fixture row iteration interrupted")

type interruptedRowDriver struct{}
type interruptedRowConn struct{}
type interruptedRows struct{ delivered bool }

func init() { sql.Register("picoflux-interrupted-row-test", interruptedRowDriver{}) }

func (interruptedRowDriver) Open(string) (driver.Conn, error) { return interruptedRowConn{}, nil }
func (interruptedRowConn) Close() error                       { return nil }
func (interruptedRowConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected Prepare")
}
func (interruptedRowConn) Begin() (driver.Tx, error) { return nil, errors.New("unexpected Begin") }
func (interruptedRowConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &interruptedRows{}, nil
}
func (*interruptedRows) Columns() []string {
	return []string{"id", "user_id", "title", "hide_globally"}
}
func (*interruptedRows) Close() error { return nil }
func (r *interruptedRows) Next(dest []driver.Value) error {
	if r.delivered {
		return errInterruptedRow
	}
	r.delivered = true
	dest[0], dest[1], dest[2], dest[3] = int64(1), int64(1), "Fixture category", false
	return nil
}

func TestCategoriesReturnsIterationErrorInsteadOfPartialRows(t *testing.T) {
	db, err := sql.Open("picoflux-interrupted-row-test", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	categories, err := NewStorage(db).Categories(1)
	if categories != nil || err == nil || !strings.Contains(err.Error(), errInterruptedRow.Error()) {
		t.Fatalf("expected the iterator failure instead of partial categories; got %v, %v", categories, err)
	}
}
