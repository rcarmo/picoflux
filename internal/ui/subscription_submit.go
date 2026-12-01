// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui // import "miniflux.app/v2/internal/ui"

import (
	"net/http"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/locale"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/proxyrotator"
	"miniflux.app/v2/internal/reader/fetcher"
	feedHandler "miniflux.app/v2/internal/reader/handler"
	"miniflux.app/v2/internal/reader/subscription"
	"miniflux.app/v2/internal/ui/form"
	"miniflux.app/v2/internal/ui/view"
)

func (h *handler) submitSubscription(w http.ResponseWriter, r *http.Request) {
	user, err := h.store.UserByID(request.UserID(r))
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	categories, err := h.store.Categories(user.ID)
	if err != nil {
		response.HTMLServerError(w, r, err)
		return
	}

	v := view.NewWithStore(h.tpl, r, h.store)
	v.Set("categories", categories)
	v.Set("menu", "feeds")
	v.Set("user", user)
	navMetadata, _ := h.store.GetNavMetadata(user.ID)
	v.Set("countUnread", navMetadata.CountUnread)
	v.Set("countErrorFeeds", navMetadata.CountErrorFeeds)
	v.Set("defaultUserAgent", config.Opts.HTTPClientUserAgent())
	v.Set("hasProxyConfigured", config.Opts.HasHTTPClientProxyURLConfigured())

	subscriptionForm := form.NewSubscriptionForm(r)
	if validationErr := subscriptionForm.Validate(); validationErr != nil {
		v.Set("form", subscriptionForm)
		v.Set("errorMessage", validationErr.Translate(user.Language))
		response.HTML(w, r, v.Render("add_subscription"))
		return
	}
	if subscriptionForm.CredentialOrigin == "" {
		subscriptionForm.CredentialOrigin = subscriptionForm.URL
	}

	var rssBridgeURL string
	var rssBridgeToken string
	if intg, err := h.store.Integration(user.ID); err == nil && intg != nil && intg.RSSBridgeEnabled {
		rssBridgeURL = intg.RSSBridgeURL
		rssBridgeToken = intg.RSSBridgeToken
	}

	requestBuilder := fetcher.NewRequestBuilder().
		WithTimeout(config.Opts.HTTPClientTimeout()).
		WithProxyRotator(proxyrotator.ProxyRotatorInstance).
		WithCustomFeedProxyURL(subscriptionForm.ProxyURL).
		WithCustomApplicationProxyURL(config.Opts.HTTPClientProxyURL()).
		UseCustomApplicationProxyURL(subscriptionForm.FetchViaProxy).
		WithUserAgent(subscriptionForm.UserAgent, config.Opts.HTTPClientUserAgent()).
		WithCookie(subscriptionForm.Cookie).
		WithUsernameAndPassword(subscriptionForm.Username, subscriptionForm.Password).
		WithCredentialOrigin(subscriptionForm.CredentialOrigin).
		IgnoreTLSErrors(subscriptionForm.AllowSelfSignedCertificates).
		DisableHTTP2(subscriptionForm.DisableHTTP2)

	subscriptionFinder := subscription.NewSubscriptionFinder(requestBuilder)
	subscriptions, localizedError := subscriptionFinder.FindSubscriptions(
		subscriptionForm.URL,
		rssBridgeURL,
		rssBridgeToken,
	)
	if localizedError != nil {
		v.Set("form", subscriptionForm)
		v.Set("errorMessage", localizedError.Translate(user.Language))
		response.HTML(w, r, v.Render("add_subscription"))
		return
	}

	n := len(subscriptions)
	switch {
	case n == 0:
		v.Set("form", subscriptionForm)
		v.Set("errorMessage", locale.NewLocalizedError("error.subscription_not_found").Translate(user.Language))
		response.HTML(w, r, v.Render("add_subscription"))
	case n == 1 && subscriptionFinder.IsFeedAlreadyDownloaded():
		scopedForm := scopeSubscriptionCredentials(subscriptionForm, subscriptions[0].URL, true)
		feed, localizedError := feedHandler.CreateFeedFromSubscriptionDiscovery(h.store, user.ID, &model.FeedCreationRequestFromSubscriptionDiscovery{
			Content:      subscriptionFinder.FeedResponseInfo().Content,
			ETag:         subscriptionFinder.FeedResponseInfo().ETag,
			LastModified: subscriptionFinder.FeedResponseInfo().LastModified,
			FeedCreationRequest: model.FeedCreationRequest{
				CategoryID:                  scopedForm.CategoryID,
				FeedURL:                     scopedForm.URL,
				AllowSelfSignedCertificates: scopedForm.AllowSelfSignedCertificates,
				Crawler:                     scopedForm.Crawler,
				IgnoreEntryUpdates:          scopedForm.IgnoreEntryUpdates,
				UserAgent:                   scopedForm.UserAgent,
				Cookie:                      scopedForm.Cookie,
				Username:                    scopedForm.Username,
				Password:                    scopedForm.Password,
				ScraperRules:                scopedForm.ScraperRules,
				RewriteRules:                scopedForm.RewriteRules,
				UrlRewriteRules:             scopedForm.UrlRewriteRules,
				BlocklistRules:              scopedForm.BlocklistRules,
				KeeplistRules:               scopedForm.KeeplistRules,
				KeepFilterEntryRules:        scopedForm.KeepFilterEntryRules,
				BlockFilterEntryRules:       scopedForm.BlockFilterEntryRules,
				FetchViaProxy:               scopedForm.FetchViaProxy,
				DisableHTTP2:                scopedForm.DisableHTTP2,
				ProxyURL:                    scopedForm.ProxyURL,
			},
		})
		if localizedError != nil {
			v.Set("form", scopedForm)
			v.Set("errorMessage", localizedError.Translate(user.Language))
			response.HTML(w, r, v.Render("add_subscription"))
			return
		}

		response.HTMLRedirect(w, r, h.routePath("/feed/%d/entries", feed.ID))
	case n == 1 && !subscriptionFinder.IsFeedAlreadyDownloaded():
		scopedForm := scopeSubscriptionCredentials(subscriptionForm, subscriptions[0].URL, false)
		feed, localizedError := feedHandler.CreateFeed(h.store, user.ID, &model.FeedCreationRequest{
			CategoryID:                  scopedForm.CategoryID,
			FeedURL:                     scopedForm.URL,
			Crawler:                     scopedForm.Crawler,
			IgnoreEntryUpdates:          scopedForm.IgnoreEntryUpdates,
			AllowSelfSignedCertificates: scopedForm.AllowSelfSignedCertificates,
			UserAgent:                   scopedForm.UserAgent,
			Cookie:                      scopedForm.Cookie,
			Username:                    scopedForm.Username,
			Password:                    scopedForm.Password,
			ScraperRules:                scopedForm.ScraperRules,
			RewriteRules:                scopedForm.RewriteRules,
			UrlRewriteRules:             scopedForm.UrlRewriteRules,
			BlocklistRules:              scopedForm.BlocklistRules,
			KeeplistRules:               scopedForm.KeeplistRules,
			KeepFilterEntryRules:        scopedForm.KeepFilterEntryRules,
			BlockFilterEntryRules:       scopedForm.BlockFilterEntryRules,
			FetchViaProxy:               scopedForm.FetchViaProxy,
			DisableHTTP2:                scopedForm.DisableHTTP2,
			ProxyURL:                    scopedForm.ProxyURL,
		})
		if localizedError != nil {
			v.Set("form", scopedForm)
			v.Set("errorMessage", localizedError.Translate(user.Language))
			response.HTML(w, r, v.Render("add_subscription"))
			return
		}

		response.HTMLRedirect(w, r, h.routePath("/feed/%d/entries", feed.ID))
	case n > 1:
		view := view.NewWithStore(h.tpl, r, h.store)
		view.Set("subscriptions", subscriptions)
		view.Set("form", subscriptionForm)
		view.Set("menu", "feeds")
		view.Set("user", user)
		navMetadata, _ := h.store.GetNavMetadata(user.ID)
		view.Set("countUnread", navMetadata.CountUnread)
		view.Set("countErrorFeeds", navMetadata.CountErrorFeeds)
		view.Set("hasProxyConfigured", config.Opts.HasHTTPClientProxyURLConfigured())

		response.HTML(w, r, view.Render("choose_subscription"))
	}
}
