// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package icon // import "miniflux.app/v2/internal/reader/icon"

import (
	"context"
	"log/slog"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/proxyrotator"
	"miniflux.app/v2/internal/reader/fetcher"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/urllib"
)

type iconChecker struct {
	store *storage.Storage
	feed  *model.Feed
}

func NewIconChecker(store *storage.Storage, feed *model.Feed) *iconChecker {
	return &iconChecker{
		store: store,
		feed:  feed,
	}
}

func (c *iconChecker) UpdateOrCreateFeedIcon() {
	c.UpdateOrCreateFeedIconContext(context.Background())
}

func (c *iconChecker) UpdateOrCreateFeedIconContext(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	requestBuilder := fetcher.NewRequestBuilder().
		WithContext(ctx).
		WithUserAgent(c.feed.UserAgent, config.Opts.HTTPClientUserAgent()).
		WithUsernameAndPassword(c.feed.Username, c.feed.Password).
		WithCookie(c.feed.Cookie).
		WithCredentialOrigin(c.feed.FeedURL).
		WithTimeout(config.Opts.HTTPClientTimeout()).
		WithProxyRotator(proxyrotator.ProxyRotatorInstance).
		WithCustomFeedProxyURL(c.feed.ProxyURL).
		WithCustomApplicationProxyURL(config.Opts.HTTPClientProxyURL()).
		UseCustomApplicationProxyURL(c.feed.FetchViaProxy).
		IgnoreTLSErrors(c.feed.AllowSelfSignedCertificates).
		DisableHTTP2(c.feed.DisableHTTP2)

	iconFinder := newIconFinder(requestBuilder, c.feed.SiteURL, c.feed.IconURL)
	if icon, err := iconFinder.findIcon(); err != nil {
		slog.Debug("Unable to find feed icon",
			slog.Int64("feed_id", c.feed.ID),
			slog.String("website_url", urllib.RedactedURL(c.feed.SiteURL)),
			slog.String("feed_icon_url", urllib.RedactedURL(c.feed.IconURL)),
			slog.Any("error", err),
		)
	} else if icon == nil {
		slog.Debug("No icon found",
			slog.Int64("feed_id", c.feed.ID),
			slog.String("website_url", urllib.RedactedURL(c.feed.SiteURL)),
			slog.String("feed_icon_url", urllib.RedactedURL(c.feed.IconURL)),
		)
	} else {
		if err := c.store.StoreFeedIconContext(ctx, c.feed.ID, icon); err != nil {
			slog.Error("Unable to store feed icon",
				slog.Int64("feed_id", c.feed.ID),
				slog.String("website_url", urllib.RedactedURL(c.feed.SiteURL)),
				slog.String("feed_icon_url", urllib.RedactedURL(c.feed.IconURL)),
				slog.Any("error", err),
			)
		} else {
			slog.Debug("Feed icon stored",
				slog.Int64("feed_id", c.feed.ID),
				slog.String("website_url", urllib.RedactedURL(c.feed.SiteURL)),
				slog.String("feed_icon_url", urllib.RedactedURL(c.feed.IconURL)),
				slog.Int64("icon_id", icon.ID),
				slog.String("icon_hash", icon.Hash),
			)
		}
	}
}

func (c *iconChecker) CreateFeedIconIfMissing() {
	c.CreateFeedIconIfMissingContext(context.Background())
}

func (c *iconChecker) CreateFeedIconIfMissingContext(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	hasIcon, err := c.store.HasFeedIconContext(ctx, c.feed.ID)
	if err != nil {
		slog.Error("Unable to check for existing feed icon",
			slog.Int64("feed_id", c.feed.ID),
			slog.Any("error", err),
		)
		return
	}
	if hasIcon {
		slog.Debug("Feed icon already exists",
			slog.Int64("feed_id", c.feed.ID),
		)
		return
	}

	c.UpdateOrCreateFeedIconContext(ctx)
}
