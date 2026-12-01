// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package handler // import "miniflux.app/v2/internal/reader/handler"

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/integration"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/proxyrotator"
	"miniflux.app/v2/internal/reader/fetcher"
	"miniflux.app/v2/internal/reader/icon"
	"miniflux.app/v2/internal/reader/parser"
	"miniflux.app/v2/internal/reader/processor"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/urllib"
)

var (
	ErrCategoryNotFound = errors.New("fetcher: category not found")
	ErrFeedNotFound     = errors.New("fetcher: feed not found")
	ErrDuplicatedFeed   = errors.New("fetcher: duplicated feed")
)

const (
	minimumFeedRefreshLease   = 5 * time.Minute
	feedRefreshReleaseTimeout = 2 * time.Second
)

func feedRefreshLease() time.Duration {
	return max(minimumFeedRefreshLease, config.Opts.HTTPClientTimeout()+time.Minute)
}

func newFeedRefreshClaimToken() (string, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(token[:]), nil
}

func feedRefreshContext(parent context.Context, store *storage.Storage, userID, feedID int64, token string, lease time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		interval := lease / 3
		if interval <= 0 {
			interval = time.Minute
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := store.RenewFeedRefreshContext(ctx, userID, feedID, token, lease); err != nil {
					slog.Warn("Feed refresh lease could not be renewed; cancelling stale owner",
						slog.Int64("user_id", userID),
						slog.Int64("feed_id", feedID),
						slog.Any("error", err),
					)
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() {
		cancel()
		<-done
	}
}

func getTranslatedLocalizedError(ctx context.Context, store *storage.Storage, userID int64, originalFeed *model.Feed, localizedError *locale.LocalizedErrorWrapper, claimToken string) *locale.LocalizedErrorWrapper {
	user, storeErr := store.UserByIDContext(ctx, userID)
	if storeErr != nil {
		return locale.NewLocalizedErrorWrapper(errors.Join(localizedError.Error(), storeErr), "error.database_error", storeErr)
	}
	if user == nil {
		return locale.NewLocalizedErrorWrapper(errors.Join(localizedError.Error(), ErrFeedNotFound), "error.feed_not_found")
	}
	originalFeed.WithTranslatedErrorMessage(localizedError.Translate(user.Language))
	if persistErr := store.UpdateFeedErrorWithClaimContext(ctx, originalFeed, claimToken, feedRefreshLease()); persistErr != nil {
		return locale.NewLocalizedErrorWrapper(errors.Join(localizedError.Error(), persistErr), "error.database_error", persistErr)
	}
	return localizedError
}

func CreateFeedFromSubscriptionDiscovery(store *storage.Storage, userID int64, feedCreationRequest *model.FeedCreationRequestFromSubscriptionDiscovery) (*model.Feed, *locale.LocalizedErrorWrapper) {
	slog.Debug("Begin feed creation process from subscription discovery",
		slog.Int64("user_id", userID),
		slog.String("feed_url", urllib.RedactedURL(feedCreationRequest.FeedURL)),
		slog.String("proxy_url", urllib.RedactedURL(feedCreationRequest.ProxyURL)),
	)

	categoryExists, storeErr := store.CategoryIDExists(userID, feedCreationRequest.CategoryID)
	if storeErr != nil {
		return nil, locale.NewLocalizedErrorWrapper(storeErr, "error.database_error", storeErr)
	}
	if !categoryExists {
		return nil, locale.NewLocalizedErrorWrapper(ErrCategoryNotFound, "error.category_not_found")
	}

	if store.FeedURLExists(userID, feedCreationRequest.FeedURL) {
		return nil, locale.NewLocalizedErrorWrapper(ErrDuplicatedFeed, "error.duplicated_feed")
	}

	subscription, parseErr := parser.ParseFeed(feedCreationRequest.FeedURL, feedCreationRequest.Content)
	if parseErr != nil {
		return nil, locale.NewLocalizedErrorWrapper(parseErr, "error.unable_to_parse_feed", parseErr)
	}

	subscription.UserID = userID
	subscription.UserAgent = feedCreationRequest.UserAgent
	subscription.Cookie = feedCreationRequest.Cookie
	subscription.Username = feedCreationRequest.Username
	subscription.Password = feedCreationRequest.Password
	subscription.Crawler = feedCreationRequest.Crawler
	subscription.IgnoreEntryUpdates = feedCreationRequest.IgnoreEntryUpdates
	subscription.Disabled = feedCreationRequest.Disabled
	subscription.IgnoreHTTPCache = feedCreationRequest.IgnoreHTTPCache
	subscription.AllowSelfSignedCertificates = feedCreationRequest.AllowSelfSignedCertificates
	subscription.FetchViaProxy = feedCreationRequest.FetchViaProxy
	subscription.ScraperRules = feedCreationRequest.ScraperRules
	subscription.RewriteRules = feedCreationRequest.RewriteRules
	subscription.BlocklistRules = feedCreationRequest.BlocklistRules
	subscription.KeeplistRules = feedCreationRequest.KeeplistRules
	subscription.UrlRewriteRules = feedCreationRequest.UrlRewriteRules
	subscription.BlockFilterEntryRules = feedCreationRequest.BlockFilterEntryRules
	subscription.KeepFilterEntryRules = feedCreationRequest.KeepFilterEntryRules
	subscription.EtagHeader = feedCreationRequest.ETag
	subscription.LastModifiedHeader = feedCreationRequest.LastModified
	subscription.FeedURL = feedCreationRequest.FeedURL
	subscription.DisableHTTP2 = feedCreationRequest.DisableHTTP2
	subscription.WithCategoryID(feedCreationRequest.CategoryID)
	subscription.ProxyURL = feedCreationRequest.ProxyURL
	subscription.CheckedNow()

	processor.ProcessFeedEntries(store, subscription, userID, true)

	if storeErr := store.CreateFeed(subscription); storeErr != nil {
		return nil, locale.NewLocalizedErrorWrapper(storeErr, "error.database_error", storeErr)
	}

	slog.Debug("Created feed",
		slog.Int64("user_id", userID),
		slog.Int64("feed_id", subscription.ID),
		slog.String("feed_url", urllib.RedactedURL(subscription.FeedURL)),
	)

	icon.NewIconChecker(store, subscription).UpdateOrCreateFeedIcon()

	return subscription, nil
}

// CreateFeed fetch, parse and store a new feed.
func CreateFeed(store *storage.Storage, userID int64, feedCreationRequest *model.FeedCreationRequest) (*model.Feed, *locale.LocalizedErrorWrapper) {
	slog.Debug("Begin feed creation process",
		slog.Int64("user_id", userID),
		slog.String("feed_url", urllib.RedactedURL(feedCreationRequest.FeedURL)),
		slog.String("proxy_url", urllib.RedactedURL(feedCreationRequest.ProxyURL)),
	)

	categoryExists, storeErr := store.CategoryIDExists(userID, feedCreationRequest.CategoryID)
	if storeErr != nil {
		return nil, locale.NewLocalizedErrorWrapper(storeErr, "error.database_error", storeErr)
	}
	if !categoryExists {
		return nil, locale.NewLocalizedErrorWrapper(ErrCategoryNotFound, "error.category_not_found")
	}

	requestBuilder := fetcher.NewRequestBuilder().
		WithUsernameAndPassword(feedCreationRequest.Username, feedCreationRequest.Password).
		WithCredentialOrigin(feedCreationRequest.FeedURL).
		WithUserAgent(feedCreationRequest.UserAgent, config.Opts.HTTPClientUserAgent()).
		WithCookie(feedCreationRequest.Cookie).
		WithTimeout(config.Opts.HTTPClientTimeout()).
		WithProxyRotator(proxyrotator.ProxyRotatorInstance).
		WithCustomFeedProxyURL(feedCreationRequest.ProxyURL).
		WithCustomApplicationProxyURL(config.Opts.HTTPClientProxyURL()).
		UseCustomApplicationProxyURL(feedCreationRequest.FetchViaProxy).
		IgnoreTLSErrors(feedCreationRequest.AllowSelfSignedCertificates).
		DisableHTTP2(feedCreationRequest.DisableHTTP2)

	responseHandler := fetcher.NewResponseHandler(requestBuilder.ExecuteRequest(feedCreationRequest.FeedURL))
	defer responseHandler.Close()

	if localizedError := responseHandler.LocalizedError(); localizedError != nil {
		slog.Warn("Unable to fetch feed", slog.String("feed_url", urllib.RedactedURL(feedCreationRequest.FeedURL)), slog.Any("error", localizedError.Error()))
		return nil, localizedError
	}

	responseBody, localizedError := responseHandler.ReadBody(config.Opts.HTTPClientMaxBodySize())
	if localizedError != nil {
		slog.Warn("Unable to fetch feed", slog.String("feed_url", urllib.RedactedURL(feedCreationRequest.FeedURL)), slog.Any("error", localizedError.Error()))
		return nil, localizedError
	}

	if store.FeedURLExists(userID, responseHandler.EffectiveURL()) || store.FeedURLExists(userID, feedCreationRequest.FeedURL) {
		return nil, locale.NewLocalizedErrorWrapper(ErrDuplicatedFeed, "error.duplicated_feed")
	}

	subscription, parseErr := parser.ParseFeed(responseHandler.EffectiveURL(), bytes.NewReader(responseBody))
	if parseErr != nil {
		return nil, locale.NewLocalizedErrorWrapper(parseErr, "error.unable_to_parse_feed", parseErr)
	}

	subscription.UserID = userID
	subscription.UserAgent = feedCreationRequest.UserAgent
	subscription.Cookie = feedCreationRequest.Cookie
	subscription.Username = feedCreationRequest.Username
	subscription.Password = feedCreationRequest.Password
	subscription.Crawler = feedCreationRequest.Crawler
	subscription.IgnoreEntryUpdates = feedCreationRequest.IgnoreEntryUpdates
	subscription.Disabled = feedCreationRequest.Disabled
	subscription.IgnoreHTTPCache = feedCreationRequest.IgnoreHTTPCache
	subscription.AllowSelfSignedCertificates = feedCreationRequest.AllowSelfSignedCertificates
	subscription.DisableHTTP2 = feedCreationRequest.DisableHTTP2
	subscription.FetchViaProxy = feedCreationRequest.FetchViaProxy
	subscription.ScraperRules = feedCreationRequest.ScraperRules
	subscription.RewriteRules = feedCreationRequest.RewriteRules
	subscription.UrlRewriteRules = feedCreationRequest.UrlRewriteRules
	subscription.BlocklistRules = feedCreationRequest.BlocklistRules
	subscription.KeeplistRules = feedCreationRequest.KeeplistRules
	subscription.BlockFilterEntryRules = feedCreationRequest.BlockFilterEntryRules
	subscription.KeepFilterEntryRules = feedCreationRequest.KeepFilterEntryRules
	subscription.HideGlobally = feedCreationRequest.HideGlobally
	subscription.NoMediaPlayer = feedCreationRequest.NoMediaPlayer
	subscription.EtagHeader = responseHandler.ETag()
	subscription.LastModifiedHeader = responseHandler.LastModified()
	storedFeedURL := responseHandler.EffectiveURL()
	if feedCreationRequest.Username != "" || feedCreationRequest.Password != "" || feedCreationRequest.Cookie != "" {
		// Keep the URL for which the user explicitly supplied credentials. A
		// redirect response must not broaden or silently rebind that secret.
		storedFeedURL = feedCreationRequest.FeedURL
	}
	subscription.FeedURL = storedFeedURL
	subscription.ProxyURL = feedCreationRequest.ProxyURL
	subscription.WithCategoryID(feedCreationRequest.CategoryID)
	subscription.CheckedNow()

	processor.ProcessFeedEntries(store, subscription, userID, true)

	if storeErr := store.CreateFeed(subscription); storeErr != nil {
		return nil, locale.NewLocalizedErrorWrapper(storeErr, "error.database_error", storeErr)
	}

	slog.Debug("Created feed",
		slog.Int64("user_id", userID),
		slog.Int64("feed_id", subscription.ID),
		slog.String("feed_url", urllib.RedactedURL(subscription.FeedURL)),
	)

	icon.NewIconChecker(store, subscription).UpdateOrCreateFeedIcon()

	return subscription, nil
}

// RefreshFeed refreshes a feed with a background context.
func RefreshFeed(store *storage.Storage, userID, feedID int64, forceRefresh bool) *locale.LocalizedErrorWrapper {
	return RefreshFeedContext(context.Background(), store, userID, feedID, forceRefresh)
}

// RefreshFeedContext refreshes a feed while fencing concurrent and stale work.
func RefreshFeedContext(ctx context.Context, store *storage.Storage, userID, feedID int64, forceRefresh bool) *locale.LocalizedErrorWrapper {
	return refreshFeedContext(ctx, store, userID, feedID, forceRefresh, false)
}

// RefreshScheduledFeedContext refreshes a scheduler-origin job. Claim time
// rechecks due and disabled state so work queued before a manual refresh is
// skipped rather than running redundantly.
func RefreshScheduledFeedContext(ctx context.Context, store *storage.Storage, userID, feedID int64) *locale.LocalizedErrorWrapper {
	return refreshFeedContext(ctx, store, userID, feedID, false, true)
}

func refreshFeedContext(ctx context.Context, store *storage.Storage, userID, feedID int64, forceRefresh, scheduled bool) *locale.LocalizedErrorWrapper {
	if err := ctx.Err(); err != nil {
		return locale.NewLocalizedErrorWrapper(err, "")
	}

	slog.Debug("Begin feed refresh process",
		slog.Int64("user_id", userID),
		slog.Int64("feed_id", feedID),
		slog.Bool("force_refresh", forceRefresh),
	)

	originalFeed, storeErr := store.FeedByIDContext(ctx, userID, feedID)
	if storeErr != nil {
		return locale.NewLocalizedErrorWrapper(storeErr, "error.database_error", storeErr)
	}

	if originalFeed == nil {
		return locale.NewLocalizedErrorWrapper(ErrFeedNotFound, "error.feed_not_found")
	}

	claimToken, err := newFeedRefreshClaimToken()
	if err != nil {
		return locale.NewLocalizedErrorWrapper(err, "error.database_error", err)
	}
	claim := store.ClaimFeedRefreshContext
	if scheduled {
		claim = store.ClaimScheduledFeedRefreshContext
	}
	claimed, claimErr := claim(ctx, userID, feedID, claimToken, feedRefreshLease())
	if claimErr != nil {
		return locale.NewLocalizedErrorWrapper(claimErr, "error.database_error", claimErr)
	}
	if !claimed {
		if scheduled {
			// The selected row is no longer due or has been disabled. This is a
			// successful stale-job discard, not an API-visible refresh failure.
			return nil
		}
		return locale.NewLocalizedErrorWrapper(storage.ErrFeedRefreshClaimed, "error.database_error", storage.ErrFeedRefreshClaimed)
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), feedRefreshReleaseTimeout)
		defer cancel()
		if releaseErr := store.ReleaseFeedRefreshContext(releaseCtx, userID, feedID, claimToken); releaseErr != nil && !errors.Is(releaseErr, storage.ErrFeedRefreshClaimLost) {
			slog.Error("Unable to release feed refresh claim",
				slog.Int64("user_id", userID),
				slog.Int64("feed_id", feedID),
				slog.Any("error", releaseErr),
			)
		}
	}()
	ctx, stopHeartbeat := feedRefreshContext(ctx, store, userID, feedID, claimToken, feedRefreshLease())
	defer stopHeartbeat()

	var pendingIntegrations *model.Integration
	var refreshEntries model.Entries
	var updateExistingEntries bool
	var feedModified bool

	weeklyEntryCount := 0
	if config.Opts.PollingScheduler() == model.SchedulerEntryFrequency {
		var weeklyCountErr error
		weeklyEntryCount, weeklyCountErr = store.WeeklyFeedEntryCountContext(ctx, userID, feedID)
		if weeklyCountErr != nil {
			return locale.NewLocalizedErrorWrapper(weeklyCountErr, "error.database_error", weeklyCountErr)
		}
	}

	originalFeed.CheckedNow()
	originalFeed.ScheduleNextCheck(weeklyEntryCount, time.Duration(0))

	requestBuilder := fetcher.NewRequestBuilder().
		WithUsernameAndPassword(originalFeed.Username, originalFeed.Password).
		WithCredentialOrigin(originalFeed.FeedURL).
		WithUserAgent(originalFeed.UserAgent, config.Opts.HTTPClientUserAgent()).
		WithCookie(originalFeed.Cookie).
		WithTimeout(config.Opts.HTTPClientTimeout()).
		WithProxyRotator(proxyrotator.ProxyRotatorInstance).
		WithCustomFeedProxyURL(originalFeed.ProxyURL).
		WithCustomApplicationProxyURL(config.Opts.HTTPClientProxyURL()).
		UseCustomApplicationProxyURL(originalFeed.FetchViaProxy).
		IgnoreTLSErrors(originalFeed.AllowSelfSignedCertificates).
		DisableHTTP2(originalFeed.DisableHTTP2)

	ignoreHTTPCache := originalFeed.IgnoreHTTPCache || forceRefresh
	if !ignoreHTTPCache {
		requestBuilder = requestBuilder.
			WithETag(originalFeed.EtagHeader).
			WithLastModified(originalFeed.LastModifiedHeader)
	}

	responseHandler := fetcher.NewResponseHandler(requestBuilder.ExecuteRequestWithContext(ctx, originalFeed.FeedURL))
	defer responseHandler.Close()

	if responseHandler.IsRateLimited() {
		retryDelay := responseHandler.ParseRetryDelay()
		calculatedNextCheckInterval := originalFeed.ScheduleNextCheck(weeklyEntryCount, retryDelay)

		slog.Warn("Feed is rate limited",
			slog.String("feed_url", urllib.RedactedURL(originalFeed.FeedURL)),
			slog.Int("retry_delay_in_seconds", int(retryDelay.Seconds())),
			slog.Int("calculated_next_check_interval_in_minutes", int(calculatedNextCheckInterval.Minutes())),
			slog.Time("new_next_check_at", originalFeed.NextCheckAt),
		)
	}

	if localizedError := responseHandler.LocalizedError(); localizedError != nil {
		slog.Warn("Unable to fetch feed",
			slog.Int64("user_id", userID),
			slog.Int64("feed_id", feedID),
			slog.String("feed_url", urllib.RedactedURL(originalFeed.FeedURL)),
			slog.Any("error", localizedError.Error()),
		)
		return getTranslatedLocalizedError(ctx, store, userID, originalFeed, localizedError, claimToken)
	}

	duplicateURL, duplicateErr := store.AnotherFeedURLExistsContext(ctx, userID, originalFeed.ID, responseHandler.EffectiveURL())
	if duplicateErr != nil {
		localizedError := locale.NewLocalizedErrorWrapper(duplicateErr, "error.database_error", duplicateErr)
		return getTranslatedLocalizedError(ctx, store, userID, originalFeed, localizedError, claimToken)
	}
	if duplicateURL {
		localizedError := locale.NewLocalizedErrorWrapper(ErrDuplicatedFeed, "error.duplicated_feed")
		return getTranslatedLocalizedError(ctx, store, userID, originalFeed, localizedError, claimToken)
	}

	if ignoreHTTPCache || responseHandler.IsModified(originalFeed.EtagHeader, originalFeed.LastModifiedHeader) {
		slog.Debug("Feed modified",
			slog.Int64("user_id", userID),
			slog.Int64("feed_id", feedID),
			slog.String("etag_header", originalFeed.EtagHeader),
			slog.String("last_modified_header", originalFeed.LastModifiedHeader),
		)

		responseBody, localizedError := responseHandler.ReadBody(config.Opts.HTTPClientMaxBodySize())
		if localizedError != nil {
			slog.Warn("Unable to fetch feed", slog.String("feed_url", urllib.RedactedURL(originalFeed.FeedURL)), slog.Any("error", localizedError.Error()))
			return getTranslatedLocalizedError(ctx, store, userID, originalFeed, localizedError, claimToken)
		}

		updatedFeed, parseErr := parser.ParseFeed(responseHandler.EffectiveURL(), bytes.NewReader(responseBody))
		if parseErr != nil {
			localizedError := locale.NewLocalizedErrorWrapper(parseErr, "error.unable_to_parse_feed", parseErr)
			if errors.Is(parseErr, parser.ErrFeedFormatNotDetected) {
				localizedError = locale.NewLocalizedErrorWrapper(parseErr, "error.feed_format_not_detected", parseErr)
			}
			return getTranslatedLocalizedError(ctx, store, userID, originalFeed, localizedError, claimToken)
		}

		// Use the RSS TTL value, or the Cache-Control or Expires HTTP headers if available.
		// Otherwise, we use the default value from the configuration (min interval parameter).
		feedTTLValue := updatedFeed.TTL
		cacheControlMaxAgeValue := responseHandler.CacheControlMaxAge()
		expiresValue := responseHandler.Expires()
		refreshDelay := max(feedTTLValue, cacheControlMaxAgeValue, expiresValue)

		// Set the next check at with updated arguments.
		calculatedNextCheckInterval := originalFeed.ScheduleNextCheck(weeklyEntryCount, refreshDelay)

		slog.Debug("Updated next check date",
			slog.Int64("user_id", userID),
			slog.Int64("feed_id", feedID),
			slog.String("feed_url", urllib.RedactedURL(originalFeed.FeedURL)),
			slog.Int("feed_ttl_minutes", int(feedTTLValue.Minutes())),
			slog.Int("cache_control_max_age_in_minutes", int(cacheControlMaxAgeValue.Minutes())),
			slog.Int("expires_in_minutes", int(expiresValue.Minutes())),
			slog.Int("refresh_delay_in_minutes", int(refreshDelay.Minutes())),
			slog.Int("calculated_next_check_interval_in_minutes", int(calculatedNextCheckInterval.Minutes())),
			slog.Time("new_next_check_at", originalFeed.NextCheckAt),
		)

		originalFeed.Entries = updatedFeed.Entries
		processor.ProcessFeedEntriesContext(ctx, store, originalFeed, userID, forceRefresh)

		// We don't update existing entries when the crawler is enabled (we crawl only inexisting entries).
		// We also skip updating existing entries if the feed has ignore_entry_updates enabled.
		// Unless it is forced to refresh.
		updateExistingEntries = forceRefresh || (!originalFeed.Crawler && !originalFeed.IgnoreEntryUpdates)
		refreshEntries = originalFeed.Entries
		feedModified = true

		userIntegrations, intErr := store.IntegrationContext(ctx, userID)
		if intErr != nil {
			slog.Error("Fetching integrations failed; the refresh process will go on, but no integrations will run this time",
				slog.Int64("user_id", userID),
				slog.Int64("feed_id", feedID),
				slog.Any("error", intErr),
			)
		} else {
			pendingIntegrations = userIntegrations
		}

		originalFeed.EtagHeader = responseHandler.ETag()
		originalFeed.LastModifiedHeader = responseHandler.LastModified()
		originalFeed.Language = updatedFeed.Language
		originalFeed.IconURL = updatedFeed.IconURL
	} else {
		slog.Debug("Feed not modified",
			slog.Int64("user_id", userID),
			slog.Int64("feed_id", feedID),
		)

		// Last-Modified may be updated even if ETag is not. In this case, per
		// RFC9111 sections 3.2 and 4.3.4, the stored response must be updated.
		if responseHandler.LastModified() != "" {
			originalFeed.LastModifiedHeader = responseHandler.LastModified()
		}
	}

	originalFeed.ResetErrorCounter()

	newEntries, storeErr := store.CommitFeedRefreshWithClaimContext(
		ctx,
		originalFeed,
		originalFeed.UserID,
		originalFeed.ID,
		refreshEntries,
		updateExistingEntries,
		claimToken,
		feedRefreshLease(),
	)
	if storeErr != nil {
		localizedError := locale.NewLocalizedErrorWrapper(storeErr, "error.database_error", storeErr)
		return getTranslatedLocalizedError(ctx, store, userID, originalFeed, localizedError, claimToken)
	}

	// Publication starts only after entries, FTS, enclosures, and refresh-owned
	// metadata have committed. It is intentionally before icon I/O so an icon
	// failure or cancellation cannot suppress delivery of committed entries.
	if pendingIntegrations != nil && len(newEntries) > 0 {
		go integration.PushEntries(originalFeed, newEntries, pendingIntegrations)
	}

	if feedModified {
		iconChecker := icon.NewIconChecker(store, originalFeed)
		if forceRefresh {
			iconChecker.UpdateOrCreateFeedIconContext(ctx)
		} else {
			iconChecker.CreateFeedIconIfMissingContext(ctx)
		}
	}
	return nil
}
