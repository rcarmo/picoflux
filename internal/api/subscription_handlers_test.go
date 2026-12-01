// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"testing"

	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/reader/subscription"
)

func TestSubscriptionDiscoveryHasCredentials(t *testing.T) {
	tests := []struct {
		name    string
		request model.SubscriptionDiscoveryRequest
		want    bool
	}{
		{"anonymous", model.SubscriptionDiscoveryRequest{URL: "https://example.org"}, false},
		{"cookie", model.SubscriptionDiscoveryRequest{URL: "https://example.org", Cookie: "session=secret"}, true},
		{"username", model.SubscriptionDiscoveryRequest{URL: "https://example.org", Username: "reader"}, true},
		{"password", model.SubscriptionDiscoveryRequest{URL: "https://example.org", Password: "secret"}, true},
		{"userinfo", model.SubscriptionDiscoveryRequest{URL: "https://reader:secret@example.org/feed"}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := subscriptionDiscoveryHasCredentials(&test.request); got != test.want {
				t.Fatalf("unexpected credential detection: got %v want %v", got, test.want)
			}
		})
	}
}

func TestScopeDiscoveredSubscriptionsAllowsAnonymousCrossOrigin(t *testing.T) {
	subscriptions := subscription.Subscriptions{
		subscription.NewSubscription("cross", "https://feeds.example.net/feed.xml", "rss"),
	}
	request := model.SubscriptionDiscoveryRequest{URL: "https://example.org/discover"}
	if scoped := scopeDiscoveredSubscriptions(&request, subscriptions); len(scoped) != 1 {
		t.Fatalf("anonymous cross-origin discovery should remain available: %v", scoped)
	}
}

func TestFilterSubscriptionsByOrigin(t *testing.T) {
	subscriptions := subscription.Subscriptions{
		subscription.NewSubscription("same", "https://example.org/feed.xml", "atom"),
		subscription.NewSubscription("same default port", "https://example.org:443/other.xml", "rss"),
		subscription.NewSubscription("cross", "https://feeds.example.net/feed.xml", "rss"),
	}

	filtered := filterSubscriptionsByOrigin("https://example.org/discover", subscriptions)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 same-origin subscriptions, got %d", len(filtered))
	}
	if filtered[0].URL != subscriptions[0].URL || filtered[1].URL != subscriptions[1].URL {
		t.Fatalf("unexpected filtered subscriptions: %v", filtered)
	}
}
