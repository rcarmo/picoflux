// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import "fmt"

// UpdateReederPreferences updates only server-backed Reeder preferences. It
// deliberately avoids reading and rewriting the rest of the user row, so a
// concurrent settings save cannot be overwritten by the sheet.
func (s *Storage) UpdateReederPreferences(userID int64, entryDirection *string, markReadOnView *bool) error {
	if entryDirection == nil && markReadOnView == nil {
		return fmt.Errorf("store: no Reeder preferences supplied")
	}
	if entryDirection != nil && markReadOnView != nil {
		_, err := s.db.Exec(`UPDATE users SET entry_direction=$1, mark_read_on_view=$2 WHERE id=$3`, *entryDirection, *markReadOnView, userID)
		return err
	}
	if entryDirection != nil {
		_, err := s.db.Exec(`UPDATE users SET entry_direction=$1 WHERE id=$2`, *entryDirection, userID)
		return err
	}
	_, err := s.db.Exec(`UPDATE users SET mark_read_on_view=$1 WHERE id=$2`, *markReadOnView, userID)
	return err
}
