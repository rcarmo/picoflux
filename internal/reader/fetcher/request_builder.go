// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package fetcher // import "miniflux.app/v2/internal/reader/fetcher"

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/proxyrotator"
	"miniflux.app/v2/internal/urllib"

	"golang.org/x/net/http/httpproxy"
)

const (
	defaultHTTPClientTimeout = 20 * time.Second
	defaultAcceptHeader      = "application/xml,application/atom+xml,application/rss+xml,application/rdf+xml,application/feed+json,text/html,*/*;q=0.9"
)

var (
	ErrHostnameResolution = errors.New("fetcher: unable to resolve request hostname")
	ErrPrivateNetworkHost = errors.New("fetcher: refusing to access private network host")
)

type RequestBuilder struct {
	headers            http.Header
	context            context.Context
	credentialOrigin   string
	clientProxyURL     *url.URL
	clientTimeout      time.Duration
	useClientProxy     bool
	withoutRedirects   bool
	ignoreTLSErrors    bool
	disableHTTP2       bool
	disableCompression bool
	proxyRotator       *proxyrotator.ProxyRotator
	feedProxyURL       string
}

func NewRequestBuilder() *RequestBuilder {
	return &RequestBuilder{
		headers:       make(http.Header),
		clientTimeout: defaultHTTPClientTimeout,
	}
}

// Clone returns an independent copy of the builder. Mutating the copy (for
// example to disable redirects for a single request) leaves the original
// untouched.
func (r *RequestBuilder) Clone() *RequestBuilder {
	clone := *r
	clone.headers = r.headers.Clone()
	return &clone
}

func (r *RequestBuilder) WithHeader(key, value string) *RequestBuilder {
	r.headers.Set(key, value)
	return r
}

func (r *RequestBuilder) WithETag(etag string) *RequestBuilder {
	if etag != "" {
		r.headers.Set("If-None-Match", etag)
	}
	return r
}

func (r *RequestBuilder) WithLastModified(lastModified string) *RequestBuilder {
	if lastModified != "" {
		r.headers.Set("If-Modified-Since", lastModified)
	}
	return r
}

func (r *RequestBuilder) WithUserAgent(userAgent string, defaultUserAgent string) *RequestBuilder {
	if userAgent != "" {
		r.headers.Set("User-Agent", userAgent)
	} else {
		r.headers.Set("User-Agent", defaultUserAgent)
	}
	return r
}

func (r *RequestBuilder) WithCookie(cookie string) *RequestBuilder {
	if cookie != "" {
		r.headers.Set("Cookie", cookie)
	}
	return r
}

func (r *RequestBuilder) WithUsernameAndPassword(username, password string) *RequestBuilder {
	if username != "" && password != "" {
		r.headers.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(username+":"+password)))
	}
	return r
}

// WithCredentialOrigin restricts cookies and authorization headers to the
// supplied HTTP(S) origin. Builders reused for article scraping or icon
// discovery must set this to the feed's persisted URL instead of allowing a
// request-time redirect to broaden the credential scope.
func (r *RequestBuilder) WithCredentialOrigin(rawURL string) *RequestBuilder {
	r.credentialOrigin = rawURL
	return r
}

// WithDefaultCredentialOrigin binds the origin only when the caller did not
// already provide a persisted credential origin.
func (r *RequestBuilder) WithDefaultCredentialOrigin(rawURL string) *RequestBuilder {
	if r.credentialOrigin == "" {
		r.credentialOrigin = rawURL
	}
	return r
}

func (r *RequestBuilder) WithProxyRotator(proxyRotator *proxyrotator.ProxyRotator) *RequestBuilder {
	r.proxyRotator = proxyRotator
	return r
}

func (r *RequestBuilder) WithCustomApplicationProxyURL(proxyURL *url.URL) *RequestBuilder {
	r.clientProxyURL = proxyURL
	return r
}

func (r *RequestBuilder) UseCustomApplicationProxyURL(value bool) *RequestBuilder {
	r.useClientProxy = value
	return r
}

func (r *RequestBuilder) WithCustomFeedProxyURL(proxyURL string) *RequestBuilder {
	r.feedProxyURL = proxyURL
	return r
}

func (r *RequestBuilder) WithTimeout(timeout time.Duration) *RequestBuilder {
	r.clientTimeout = timeout
	return r
}

func (r *RequestBuilder) WithoutRedirects() *RequestBuilder {
	r.withoutRedirects = true
	return r
}

func (r *RequestBuilder) DisableHTTP2(value bool) *RequestBuilder {
	r.disableHTTP2 = value
	return r
}

func (r *RequestBuilder) IgnoreTLSErrors(value bool) *RequestBuilder {
	r.ignoreTLSErrors = value
	return r
}

func (r *RequestBuilder) WithoutCompression() *RequestBuilder {
	r.disableCompression = true
	return r
}

func (r *RequestBuilder) WithContext(ctx context.Context) *RequestBuilder {
	if ctx == nil {
		ctx = context.Background()
	}
	r.context = ctx
	return r
}

func (r *RequestBuilder) ExecuteRequest(requestURL string) (*http.Response, error) {
	ctx := r.context
	if ctx == nil {
		ctx = context.Background()
	}
	return r.ExecuteRequestWithContext(ctx, requestURL)
}

func (r *RequestBuilder) ExecuteRequestWithContext(ctx context.Context, requestURL string) (*http.Response, error) {
	var clientProxyURL *url.URL
	proxyIsOperatorTrusted := false

	switch {
	case r.feedProxyURL != "":
		var err error
		clientProxyURL, err = url.Parse(r.feedProxyURL)
		if err != nil {
			return nil, fmt.Errorf(`fetcher: invalid feed proxy URL %q: %w`, urllib.RedactedURL(r.feedProxyURL), urllib.RedactURLInError(err))
		}
		if !urllib.IsValidProxyURL(r.feedProxyURL) {
			return nil, fmt.Errorf("fetcher: invalid feed proxy URL %q", urllib.RedactedURL(r.feedProxyURL))
		}
		if config.Opts == nil || !config.Opts.FetcherAllowPrivateNetworks() {
			return nil, errors.New("fetcher: user-supplied feed proxies are disabled while private-network egress is blocked; configure an operator proxy instead")
		}
	case r.useClientProxy && r.clientProxyURL != nil:
		clientProxyURL = r.clientProxyURL
		proxyIsOperatorTrusted = true
	case r.proxyRotator != nil && r.proxyRotator.HasProxies():
		clientProxyURL = r.proxyRotator.GetNextProxy()
		proxyIsOperatorTrusted = true
	}

	directDialer := &net.Dialer{
		Timeout:   10 * time.Second, // Default is 30s.
		KeepAlive: 15 * time.Second, // Default is 30s.
	}

	proxyDialer := &net.Dialer{
		Timeout:   10 * time.Second, // Default is 30s.
		KeepAlive: 15 * time.Second, // Default is 30s.
	}

	// The proxy is resolved with httpproxy rather than http.ProxyFromEnvironment,
	// which caches the environment on first use. Routing and the trusted hop below
	// are then decided by the same call.
	envProxyFunc := httpproxy.FromEnvironment().ProxyFunc()

	trustedProxy := &trustedProxyAddress{}
	if proxyIsOperatorTrusted {
		trustedProxy.set(clientProxyURL)
	}

	// Perform the private-network check inside the dialer's Control callback,
	// which fires after DNS resolution but before the TCP connection is made.
	// This eliminates TOCTOU / DNS-rebinding vulnerabilities: the resolved IP
	// that is checked is exactly the IP that will be connected to.
	allowPrivateNetworks := config.Opts == nil || config.Opts.FetcherAllowPrivateNetworks()
	if !allowPrivateNetworks {
		directDialer.Control = func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}

			ip := net.ParseIP(host)
			if urllib.IsNonPublicIP(ip) {
				return fmt.Errorf("%w %q", ErrPrivateNetworkHost, host)
			}

			return nil
		}
	}

	transport := &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			proxyURL, err := envProxyFunc(req.URL)
			if err == nil {
				trustedProxy.set(proxyURL)
			}

			return proxyURL, err
		},
		// Setting `DialContext` disables HTTP/2, this option forces the transport to try HTTP/2 regardless.
		ForceAttemptHTTP2: true,
		MaxIdleConns:      50,               // Default is 100.
		IdleConnTimeout:   10 * time.Second, // Default is 90s.
	}

	transport.DialContext = directDialer.DialContext
	if !allowPrivateNetworks {
		// Only operator-selected proxies are a trusted hop. Keep the private-network
		// check for direct requests, redirects, and user-selected per-feed proxies.
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if trustedProxy.matches(normalizeDialAddress(addr)) {
				return proxyDialer.DialContext(ctx, network, addr)
			}

			return directDialer.DialContext(ctx, network, addr)
		}
	}

	if r.ignoreTLSErrors {
		//  Add insecure ciphers if we are ignoring TLS errors. This allows to connect to badly configured servers anyway
		ciphers := slices.Concat(tls.CipherSuites(), tls.InsecureCipherSuites())
		cipherSuites := make([]uint16, 0, len(ciphers))
		for _, cipher := range ciphers {
			cipherSuites = append(cipherSuites, cipher.ID)
		}
		transport.TLSClientConfig = &tls.Config{
			CipherSuites:       cipherSuites,
			InsecureSkipVerify: true,
		}
	}

	if r.disableHTTP2 {
		transport.ForceAttemptHTTP2 = false

		// https://pkg.go.dev/net/http#hdr-HTTP_2
		// Programs that must disable HTTP/2 can do so by setting [Transport.TLSNextProto] (for clients) or [Server.TLSNextProto] (for servers) to a non-nil, empty map.
		transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}

	var clientProxyURLRedacted string
	if clientProxyURL != nil {
		transport.Proxy = http.ProxyURL(clientProxyURL)
		clientProxyURLRedacted = urllib.RedactedURL(clientProxyURL.String())
	}

	client := &http.Client{
		Timeout:   r.clientTimeout,
		Transport: transport,
	}

	req, err := http.NewRequestWithContext(ctx, "GET", requestURL, nil)
	if err != nil {
		return nil, urllib.RedactURLInError(err)
	}

	credentialURL := req.URL
	if r.credentialOrigin != "" {
		credentialURL, err = url.Parse(r.credentialOrigin)
		if err != nil || !credentialURL.IsAbs() || credentialURL.Host == "" {
			return nil, fmt.Errorf("fetcher: invalid credential origin %q", urllib.RedactedURL(r.credentialOrigin))
		}
	}

	requestHeaders := r.headers.Clone()
	if !sameOrigin(req.URL, credentialURL) {
		stripSensitiveHeaders(requestHeaders)
		req.URL.User = nil
	}
	req.Header = requestHeaders

	client.CheckRedirect = func(redirectedRequest *http.Request, via []*http.Request) error {
		if r.withoutRedirects {
			return http.ErrUseLastResponse
		}
		if len(via) >= 10 {
			return errors.New("fetcher: stopped after 10 redirects")
		}

		previous := via[len(via)-1]
		if previous.URL.Scheme == "https" && redirectedRequest.URL.Scheme != "https" && requestHasSensitiveHeaders(previous) {
			return errors.New("fetcher: refusing to send authenticated request to downgraded redirect")
		}
		if !sameOrigin(redirectedRequest.URL, credentialURL) {
			stripSensitiveHeaders(redirectedRequest.Header)
			redirectedRequest.Header.Del("Referer")
			redirectedRequest.URL.User = nil
		}
		if !allowPrivateNetworks && clientProxyURL != nil && !proxyIsOperatorTrusted {
			return ensurePublicRequestTarget(ctx, redirectedRequest.URL)
		}
		return nil
	}

	if !allowPrivateNetworks && clientProxyURL != nil && !proxyIsOperatorTrusted {
		if err := ensurePublicRequestTarget(req.Context(), req.URL); err != nil {
			return nil, err
		}
	}
	if r.disableCompression {
		req.Header.Set("Accept-Encoding", "identity")
	} else {
		req.Header.Set("Accept-Encoding", "br,gzip")
	}

	// Set default Accept header if not already set.
	// Note that for the media proxy requests, we need to forward the browser Accept header.
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", defaultAcceptHeader)
	}

	req.Header.Set("Connection", "close")

	slog.Debug("Making outgoing request", slog.Group("request",
		slog.String("method", req.Method),
		slog.String("url", urllib.RedactedURL(req.URL.String())),
		slog.Any("headers", redactedHeaders(req.Header)),
		slog.Bool("without_redirects", r.withoutRedirects),
		slog.Bool("use_app_client_proxy", r.useClientProxy),
		slog.String("client_proxy_url", clientProxyURLRedacted),
		slog.Bool("ignore_tls_errors", r.ignoreTLSErrors),
		slog.Bool("disable_http2", r.disableHTTP2),
	))

	response, err := client.Do(req)
	return response, urllib.RedactURLInError(err)
}

func sameOrigin(left, right *url.URL) bool {
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(left.Scheme, right.Scheme) &&
		strings.EqualFold(left.Hostname(), right.Hostname()) &&
		effectivePort(left) == effectivePort(right)
}

func effectivePort(candidate *url.URL) string {
	if port := candidate.Port(); port != "" {
		return port
	}
	if candidate.Scheme == "http" {
		return "80"
	}
	if candidate.Scheme == "https" {
		return "443"
	}
	return ""
}

func requestHasSensitiveHeaders(request *http.Request) bool {
	if request == nil {
		return false
	}
	for name := range request.Header {
		if isSensitiveFetcherHeader(name) {
			return true
		}
	}
	return request.URL != nil && request.URL.User != nil
}

func stripSensitiveHeaders(headers http.Header) {
	for name := range headers {
		if isSensitiveFetcherHeader(name) {
			headers.Del(name)
		}
	}
}

func isSensitiveFetcherHeader(name string) bool {
	name = strings.ToLower(name)
	return name == "authorization" ||
		name == "cookie" ||
		name == "proxy-authorization" ||
		strings.Contains(name, "api-key") ||
		strings.Contains(name, "apikey") ||
		strings.Contains(name, "token") ||
		strings.Contains(name, "secret") ||
		strings.HasSuffix(name, "-key")
}

func ensurePublicRequestTarget(ctx context.Context, target *url.URL) error {
	if target == nil || target.Hostname() == "" {
		return ErrHostnameResolution
	}

	if ip := net.ParseIP(target.Hostname()); ip != nil {
		if urllib.IsNonPublicIP(ip) {
			return fmt.Errorf("%w %q", ErrPrivateNetworkHost, target.Hostname())
		}
		return nil
	}

	addresses, err := net.DefaultResolver.LookupIP(ctx, "ip", target.Hostname())
	if err != nil {
		return fmt.Errorf("%w %q: %v", ErrHostnameResolution, target.Hostname(), err)
	}
	if len(addresses) == 0 {
		return fmt.Errorf("%w %q", ErrHostnameResolution, target.Hostname())
	}
	for _, address := range addresses {
		if urllib.IsNonPublicIP(address) {
			return fmt.Errorf("%w %q", ErrPrivateNetworkHost, target.Hostname())
		}
	}
	return nil
}

// redactedHeaders returns a copy of headers with the credential values replaced, for logging.
func redactedHeaders(headers http.Header) http.Header {
	redacted := headers.Clone()
	for headerName := range redacted {
		if isSensitiveFetcherHeader(headerName) {
			redacted.Set(headerName, "<redacted>")
		}
	}
	return redacted
}

func normalizeDialAddress(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}

	return net.JoinHostPort(strings.ToLower(host), port)
}

func normalizeProxyDialAddress(proxyURL *url.URL) string {
	if proxyURL == nil {
		return ""
	}

	port := proxyURL.Port()
	if port == "" {
		switch strings.ToLower(proxyURL.Scheme) {
		case "", "http":
			port = "80"
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			return ""
		}
	}

	return net.JoinHostPort(strings.ToLower(proxyURL.Hostname()), port)
}

// trustedProxyAddress records only the proxy selected for the current hop.
// Redirects may switch environment proxies; retaining older proxy addresses
// would incorrectly trust a later direct connection to an old proxy host.
type trustedProxyAddress struct {
	mu      sync.RWMutex
	address string
}

func (p *trustedProxyAddress) set(proxyURL *url.URL) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.address = normalizeProxyDialAddress(proxyURL)
}

func (p *trustedProxyAddress) matches(address string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.address != "" && p.address == address
}
