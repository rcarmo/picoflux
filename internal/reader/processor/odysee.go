// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package processor // import "miniflux.app/v2/internal/reader/processor"

import (
	"context"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/urllib"
)

func shouldFetchOdyseeWatchTime(entry *model.Entry) bool {
	if !config.Opts.FetchOdyseeWatchTime() {
		return false
	}

	return urllib.DomainWithoutWWW(entry.URL) == "odysee.com"
}

func fetchOdyseeWatchTime(websiteURL string) (int, error) {
	return fetchOdyseeWatchTimeContext(context.Background(), websiteURL)
}

func fetchOdyseeWatchTimeContext(ctx context.Context, websiteURL string) (int, error) {
	return fetchWatchTimeContext(ctx, websiteURL, `meta[property="og:video:duration"]`, false)
}
