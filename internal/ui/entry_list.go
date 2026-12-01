// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
)

const reederContentPrefixLength = 4096

func withListContent(builder *storage.EntryQueryBuilder, user *model.User) *storage.EntryQueryBuilder {
	if user.Theme == "reeder" {
		return builder.WithContentPrefix(reederContentPrefixLength).WithEnclosures()
	}
	return builder.WithoutContent()
}
