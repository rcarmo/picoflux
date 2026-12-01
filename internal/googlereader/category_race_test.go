// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/database"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
)

func TestGetOrCreateCategoryHandlesConcurrentEquivalentTitles(t *testing.T) {
	previousOptions := config.Opts
	config.Opts = config.NewConfigOptions()
	t.Cleanup(func() { config.Opts = previousOptions })

	db, err := database.NewConnectionPool(filepath.Join(t.TempDir(), "category-race.db"), 1, 8, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := storage.NewStorage(db)
	user, err := store.CreateUser(&model.UserCreationRequest{Username: "reader", Password: "test-password"})
	if err != nil {
		t.Fatal(err)
	}

	const workers = 8
	categories := make(chan *model.Category, workers)
	errs := make(chan error, workers)
	start := make(chan struct{})
	var wait sync.WaitGroup
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			<-start
			title := "News"
			if i%2 == 1 {
				title = "news"
			}
			category, err := getOrCreateCategory(Stream{Type: LabelStream, ID: title}, store, user.ID)
			categories <- category
			errs <- err
		}(i)
	}
	close(start)
	wait.Wait()
	close(categories)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent category creation failed: %v", err)
		}
	}
	for category := range categories {
		if category == nil {
			t.Fatal("get-or-create returned no category")
		}
	}

	all, err := store.Categories(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, category := range all {
		if category.Title == "News" || category.Title == "news" {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("got %d case-insensitively duplicate categories, want 1", matches)
	}
}
