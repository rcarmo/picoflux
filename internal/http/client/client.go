// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package client // import "miniflux.app/v2/internal/http/client"

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/urllib"
	"miniflux.app/v2/internal/version"
)

const (
	defaultRequestTimeout          = 10 * time.Second
	maxIntegrationResponseBodySize = 1 << 20
	maxRedirects                   = 10
)

var (
	diagnosticSecretPattern = regexp.MustCompile(`(?i)(authorization|token|password|secret|api[_-]?key)(["']?\s*[:=]\s*["']?)[^"'\s,;}]+`)
	diagnosticBearerPattern = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`)

	// ErrPrivateNetwork is returned when a connection to a private network is blocked.
	ErrPrivateNetwork = errors.New("client: connection to private network is blocked")
	// ErrInsecureRedirect is returned when a credentialed request would be sent to another origin or downgraded.
	ErrInsecureRedirect = errors.New("client: refusing credentialed redirect")
)

// Options holds configuration for creating an HTTP client.
type Options struct {
	Timeout              time.Duration
	BlockPrivateNetworks bool
}

// NewClientWithOptions creates a new HTTP client with the specified options.
func NewClientWithOptions(opts Options) *http.Client {
	var transport http.RoundTripper = http.DefaultTransport.(*http.Transport).Clone()

	if opts.BlockPrivateNetworks {
		dialer := &net.Dialer{Timeout: opts.Timeout}
		transport = &http.Transport{
			// The check is performed at connect time on the actual resolved IP, which eliminates TOCTOU / DNS-rebinding vulnerabilities.
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, fmt.Errorf("client: unable to parse address %q: %w", addr, err)
				}

				addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, fmt.Errorf("client: unable to resolve host %q: %w", host, err)
				}

				var safeIP net.IP
				for _, address := range addresses {
					if !urllib.IsNonPublicIP(address.IP) {
						safeIP = address.IP
						break
					}
				}

				if safeIP == nil {
					return nil, fmt.Errorf("%w: host %q resolves to a non-public IP address", ErrPrivateNetwork, host)
				}

				safeAddr := net.JoinHostPort(safeIP.String(), port)
				return dialer.DialContext(ctx, network, safeAddr)
			},
		}
	}

	return &http.Client{
		Timeout: opts.Timeout,
		Transport: &responseLimitRoundTripper{
			base: transport,
		},
		CheckRedirect: credentialSafeRedirect,
	}
}

// responseLimitRoundTripper bounds all integration response bodies, including
// errors from adapters that read their response before parsing it.
type responseLimitRoundTripper struct {
	base http.RoundTripper
}

func (r *responseLimitRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := r.base.RoundTrip(request)
	if err != nil || response == nil || response.Body == nil {
		return response, err
	}
	if response.ContentLength > maxIntegrationResponseBodySize {
		response.Body.Close()
		return nil, &http.MaxBytesError{Limit: maxIntegrationResponseBodySize}
	}
	response.Body = http.MaxBytesReader(nil, response.Body, maxIntegrationResponseBodySize)
	return response, nil
}

func credentialSafeRedirect(request *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if len(via) >= maxRedirects {
		return errors.New("client: stopped after 10 redirects")
	}
	authorizedRequest := via[0]
	credentialsPresent := requestHasSensitiveData(authorizedRequest)
	crossOrigin := !sameOriginURL(authorizedRequest.URL, request.URL)

	if credentialsPresent && authorizedRequest.URL.Scheme == "https" && request.URL.Scheme != "https" {
		return fmt.Errorf("%w: HTTPS downgrade", ErrInsecureRedirect)
	}
	if crossOrigin && request.Body != nil && request.Method != http.MethodGet && request.Method != http.MethodHead {
		return fmt.Errorf("%w: request body would cross origins", ErrInsecureRedirect)
	}
	if crossOrigin {
		stripSensitiveHeaders(request.Header)
		request.Header.Del("Referer")
		request.URL.User = nil
	}
	return nil
}

func sameOriginURL(left, right *url.URL) bool {
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(left.Scheme, right.Scheme) &&
		strings.EqualFold(left.Hostname(), right.Hostname()) &&
		effectiveURLPort(left) == effectiveURLPort(right)
}

func effectiveURLPort(candidate *url.URL) string {
	if port := candidate.Port(); port != "" {
		return port
	}
	switch strings.ToLower(candidate.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func requestHasSensitiveData(request *http.Request) bool {
	if request == nil {
		return false
	}
	if request.URL != nil && request.URL.User != nil {
		return true
	}
	for name := range request.Header {
		if isSensitiveHeader(name) {
			return true
		}
	}
	return request.Body != nil && request.Method != http.MethodGet && request.Method != http.MethodHead
}

func stripSensitiveHeaders(headers http.Header) {
	for name := range headers {
		if isSensitiveHeader(name) {
			headers.Del(name)
		}
	}
}

func isSensitiveHeader(name string) bool {
	name = strings.ToLower(name)
	return name == "authorization" ||
		name == "cookie" ||
		name == "proxy-authorization" ||
		strings.Contains(name, "api-key") ||
		strings.Contains(name, "apikey") ||
		strings.Contains(name, "token") ||
		strings.Contains(name, "secret") ||
		strings.Contains(name, "signature") ||
		strings.HasSuffix(name, "-key")
}

// SafeResponseDiagnostic returns a short, single-line response excerpt safe
// for inclusion in errors and logs.
func SafeResponseDiagnostic(body []byte) string {
	const maximum = 512
	if len(body) > maximum {
		body = body[:maximum]
	}
	text := strings.ToValidUTF8(string(body), "�")
	text = diagnosticBearerPattern.ReplaceAllString(text, `${1}xxxxx`)
	text = diagnosticSecretPattern.ReplaceAllString(text, `${1}${2}xxxxx`)
	text = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	if len(text) > maximum {
		text = strings.ToValidUTF8(text[:maximum], "�")
	}
	return strings.TrimSpace(text)
}

// requestBuilder builds and executes HTTP requests with the builder pattern.
type requestBuilder struct {
	err            error
	endpoint       string
	method         string
	body           io.Reader
	headers        http.Header
	secretEndpoint bool
}

// NewRequestBuilder creates a new request builder for the given endpoint.
func NewRequestBuilder(endpoint string) *requestBuilder {
	return &requestBuilder{
		endpoint: endpoint,
		method:   http.MethodGet,
		headers:  make(http.Header),
	}
}

// WithMethod sets the HTTP method.
func (r *requestBuilder) WithMethod(method string) *requestBuilder {
	r.method = method
	return r
}

// WithHeader sets a header value.
func (r *requestBuilder) WithHeader(key, value string) *requestBuilder {
	r.headers.Set(key, value)
	return r
}

// WithSecretEndpoint keeps the path and query of the endpoint out of the
// returned errors, for endpoints that embed a secret such as a webhook token.
func (r *requestBuilder) WithSecretEndpoint() *requestBuilder {
	r.secretEndpoint = true
	return r
}

// WithJSON marshals payload as JSON, sets the body and Content-Type.
func (r *requestBuilder) WithJSON(payload any) *requestBuilder {
	requestBody, err := json.Marshal(payload)
	if err != nil {
		r.err = fmt.Errorf("unable to encode request body: %w", err)
		return r
	}

	return r.WithJSONBody(requestBody)
}

// WithJSONBody sets an already-marshaled JSON body and the Content-Type.
// It is useful when the caller needs the encoded payload for another
// purpose (e.g. computing a signature) to avoid marshaling it twice.
func (r *requestBuilder) WithJSONBody(body []byte) *requestBuilder {
	r.body = bytes.NewReader(body)
	r.headers.Set("Content-Type", "application/json")
	return r
}

// Do builds and executes the request.
//
// Private networks are blocked unless explicitly allowed through the
// INTEGRATION_ALLOW_PRIVATE_NETWORKS option.
func (r *requestBuilder) Do() (*http.Response, error) {
	if r.err != nil {
		return nil, r.err
	}

	// The request is assembled lazily here rather than being stored as a
	// prebuilt *http.Request in the builder: http.NewRequest inspects the
	// body's concrete type (e.g. *bytes.Reader) to populate ContentLength and
	// GetBody. Constructing it only once the body is known yields a correct
	// Content-Length header and lets the client replay the body on redirects.
	req, err := http.NewRequest(r.method, r.endpoint, r.body)
	if err != nil {
		return nil, fmt.Errorf("unable to create request: %w", r.redactURL(err))
	}

	for key, values := range r.headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	req.Header.Set("User-Agent", "Miniflux/"+version.Version)

	clientOptions := Options{
		Timeout:              defaultRequestTimeout,
		BlockPrivateNetworks: !config.Opts.IntegrationAllowPrivateNetworks(),
	}

	response, err := NewClientWithOptions(clientOptions).Do(req)
	if err != nil {
		return nil, fmt.Errorf("unable to send request: %w", r.redactURL(err))
	}

	return response, nil
}

func (r *requestBuilder) redactURL(err error) error {
	if r.secretEndpoint {
		return urllib.RedactSecretURLInError(err)
	}
	return urllib.RedactURLInError(err)
}
