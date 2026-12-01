// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"testing"

	"miniflux.app/v2/internal/ui/form"
)

func TestScopeSubscriptionCredentials(t *testing.T) {
	base := form.SubscriptionForm{
		URL:              "https://feeds.example.org/discover",
		CredentialOrigin: "https://feeds.example.org/discover",
		Username:         "reader",
		Password:         "secret",
		Cookie:           "session=secret",
		UserAgent:        "Picoflux",
	}

	sameOrigin := scopeSubscriptionCredentials(&base, "https://feeds.example.org/atom.xml", false)
	if sameOrigin.Username == "" || sameOrigin.Cookie == "" {
		t.Fatal("same-origin feed lost configured credentials")
	}
	if sameOrigin.UserAgent != base.UserAgent {
		t.Fatal("same-origin scope changed non-sensitive options")
	}

	crossOrigin := scopeSubscriptionCredentials(&base, "https://cdn.example.org/feed.xml", false)
	if crossOrigin.Username != "" || crossOrigin.Password != "" || crossOrigin.Cookie != "" {
		t.Fatal("cross-origin discovered feed retained credentials")
	}
	if crossOrigin.UserAgent != base.UserAgent {
		t.Fatal("cross-origin scope changed non-sensitive options")
	}
	if crossOrigin.URL != "https://cdn.example.org/feed.xml" {
		t.Fatalf("unexpected cross-origin target: %q", crossOrigin.URL)
	}

	downloaded := scopeSubscriptionCredentials(&base, "https://cdn.example.org/redirected.xml", true)
	if downloaded.URL != base.CredentialOrigin {
		t.Fatalf("downloaded redirect rebound persisted URL to %q", downloaded.URL)
	}
	if downloaded.Username == "" || downloaded.Cookie == "" {
		t.Fatal("downloaded redirect lost credentials for its authorized origin")
	}
}

func TestScopeSubscriptionURLUserinfo(t *testing.T) {
	base := form.SubscriptionForm{URL: "https://reader:secret@feeds.example.org/feed"}
	crossOrigin := scopeSubscriptionCredentials(&base, "https://cdn.example.org/feed.xml", false)
	if crossOrigin.URL != "https://cdn.example.org/feed.xml" {
		t.Fatalf("unexpected cross-origin URL: %q", crossOrigin.URL)
	}
	if crossOrigin.Username != "" || crossOrigin.Password != "" || crossOrigin.Cookie != "" {
		t.Fatal("cross-origin transition added configured credentials")
	}
}
