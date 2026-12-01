// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"math"
	"strconv"
	"testing"
	"time"
)

func TestCheckedDurationRejectsOverflowAndNonPositiveValues(t *testing.T) {
	tooLarge := strconv.FormatInt(math.MaxInt64/int64(time.Minute)+1, 10)
	for _, value := range []string{"-1", "invalid", tooLarge} {
		if _, err := checkedDurationValue(value, time.Minute, time.Minute); err == nil {
			t.Errorf("checkedDurationValue(%q) accepted invalid duration", value)
		}
	}
	if got, err := checkedDurationValue("2", time.Minute, 0); err != nil || got != 2*time.Minute {
		t.Fatalf("valid duration: got=%v err=%v", got, err)
	}
	if got, err := checkedDurationValue("0", time.Hour, time.Hour); err != nil || got != 0 {
		t.Fatalf("zero duration used to disable cleanup: got=%v err=%v", got, err)
	}
}

func TestWorkerAndBatchCountsHaveSafeBounds(t *testing.T) {
	for _, setting := range []string{"BATCH_SIZE=100001", "CLEANUP_ARCHIVE_BATCH_SIZE=1000001", "WORKER_POOL_SIZE=257", "SCHEDULER_ENTRY_FREQUENCY_FACTOR=1000001"} {
		parser := NewConfigParser()
		if err := parser.parseLines([]string{setting}); err == nil {
			t.Errorf("accepted unsafe setting %q", setting)
		}
	}

	parser := NewConfigParser()
	if err := parser.parseLines([]string{"BATCH_SIZE=100", "CLEANUP_ARCHIVE_BATCH_SIZE=10000", "WORKER_POOL_SIZE=16"}); err != nil {
		t.Fatalf("normal bounds rejected: %v", err)
	}
}
