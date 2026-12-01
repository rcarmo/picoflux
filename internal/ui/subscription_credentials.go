// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/url"

	"miniflux.app/v2/internal/ui/form"
	"miniflux.app/v2/internal/urllib"
)

// scopeSubscriptionCredentials binds configured feed credentials to the origin
// that the user supplied during discovery. A discovered feed on another origin
// is still usable, but it must be fetched anonymously. When the discovery
// request already downloaded a feed, keep the original URL so refreshes cannot
// rebind credentials to a redirected effective URL.
func scopeSubscriptionCredentials(original *form.SubscriptionForm, targetURL string, alreadyDownloaded bool) *form.SubscriptionForm {
	scoped := *original
	origin := original.CredentialOrigin
	if origin == "" {
		origin = original.URL
	}
	scoped.CredentialOrigin = origin
	scoped.URL = targetURL

	if urllib.IsSameOrigin(origin, targetURL) || !subscriptionHasCredentials(original) {
		return &scoped
	}
	if alreadyDownloaded {
		scoped.URL = origin
		return &scoped
	}

	scoped.Username = ""
	scoped.Password = ""
	scoped.Cookie = ""
	return &scoped
}

func subscriptionHasCredentials(candidate *form.SubscriptionForm) bool {
	if candidate.Username != "" || candidate.Password != "" || candidate.Cookie != "" {
		return true
	}
	source := candidate.CredentialOrigin
	if source == "" {
		source = candidate.URL
	}
	parsed, err := url.Parse(source)
	return err == nil && parsed.User != nil
}
