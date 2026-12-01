// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/version"
)

func TestNewClientWithoutBlockingPrivateNetworks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClientWithOptions(Options{Timeout: 5 * time.Second})
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", resp.StatusCode)
	}
}

func TestBlockPrivateNetworksBlocksLoopback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClientWithOptions(Options{Timeout: 5 * time.Second, BlockPrivateNetworks: true})
	_, err := client.Get(server.URL)
	if err == nil {
		t.Fatal("Expected an error when connecting to loopback address, got nil")
	}

	if !errors.Is(err, ErrPrivateNetwork) {
		t.Fatalf("Expected ErrPrivateNetwork, got %v", err)
	}
}

func TestBlockPrivateNetworksAllowsPublicIPs(t *testing.T) {
	client := NewClientWithOptions(Options{Timeout: 5 * time.Second, BlockPrivateNetworks: true})
	if client == nil {
		t.Fatal("Expected non-nil client")
	}

	limited, ok := client.Transport.(*responseLimitRoundTripper)
	if !ok {
		t.Fatal("Expected response-limiting transport")
	}
	transport, ok := limited.base.(*http.Transport)
	if !ok {
		t.Fatal("Expected custom http.Transport when blockPrivateNetworks is true")
	}
	if transport.DialContext == nil {
		t.Fatal("Expected custom DialContext when blockPrivateNetworks is true")
	}
}

func TestResponseLimitTransportWhenNotBlocking(t *testing.T) {
	client := NewClientWithOptions(Options{Timeout: 5 * time.Second})
	if _, ok := client.Transport.(*responseLimitRoundTripper); !ok {
		t.Fatal("Expected response-limiting transport when blockPrivateNetworks is false")
	}
}

func TestBlockPrivateNetworksBlocksPrivateIP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server.Listener = listener
	server.Start()
	defer server.Close()

	client := NewClientWithOptions(Options{Timeout: 5 * time.Second, BlockPrivateNetworks: true})
	_, err = client.Get(server.URL)
	if err == nil {
		t.Fatal("Expected error when connecting to private IP")
	}

	if !errors.Is(err, ErrPrivateNetwork) {
		t.Fatalf("Expected ErrPrivateNetwork, got: %v", err)
	}
}

func TestBlockPrivateNetworksAllowsLoopbackWhenDisabled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClientWithOptions(Options{Timeout: 5 * time.Second})
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("Expected no error when blockPrivateNetworks is false, got %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", resp.StatusCode)
	}
}

func TestRequestBuilderWithJSON(t *testing.T) {
	configureIntegrationAllowPrivateNetworksOption(t)

	var gotMethod, gotContentType, gotUserAgent, gotAuth, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		gotUserAgent = r.Header.Get("User-Agent")
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	response, err := NewRequestBuilder(server.URL).
		WithMethod(http.MethodPost).
		WithHeader("Authorization", "Bearer secret").
		WithJSON(map[string]string{"hello": "world"}).
		Do()
	if err != nil {
		t.Fatalf("request execution failed: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusCreated {
		t.Errorf("expected status %d, got %d", http.StatusCreated, response.StatusCode)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("expected method POST, got %s", gotMethod)
	}
	if gotContentType != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", gotContentType)
	}
	if want := "Miniflux/" + version.Version; gotUserAgent != want {
		t.Errorf("expected User-Agent %q, got %q", want, gotUserAgent)
	}
	if gotAuth != "Bearer secret" {
		t.Errorf("expected Authorization %q, got %q", "Bearer secret", gotAuth)
	}
	if gotBody != `{"hello":"world"}` {
		t.Errorf("expected body %q, got %q", `{"hello":"world"}`, gotBody)
	}
}

func TestRequestBuilderWithInvalidEndpoint(t *testing.T) {
	_, err := NewRequestBuilder("://invalid").WithMethod(http.MethodPost).WithJSON(nil).Do()
	if err == nil {
		t.Fatal("expected an error for an invalid endpoint, got nil")
	}
}

func TestRequestBuilderWithSecretEndpointRedactsErrors(t *testing.T) {
	configureIntegrationAllowPrivateNetworksOption(t)

	const secret = "secret-token"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("unable to hijack connection: %v", err)
			return
		}
		connection.Close()
	}))
	defer server.Close()

	tests := []struct {
		name            string
		endpoint        string
		wantErrContains string
	}{
		{
			name:            "connection fails",
			endpoint:        server.URL + "/webhooks/" + secret + "?token=" + secret,
			wantErrContains: `unable to send request: Post "` + server.URL + `/xxxxx"`,
		},
		{
			name:            "invalid endpoint",
			endpoint:        server.URL + "/webhooks/" + secret + "\n",
			wantErrContains: `unable to create request: parse "xxxxx"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response, err := NewRequestBuilder(tt.endpoint).
				WithMethod(http.MethodPost).
				WithSecretEndpoint().
				Do()
			if err == nil {
				response.Body.Close()
				t.Fatal("expected an error, got nil")
			}

			if strings.Contains(err.Error(), secret) {
				t.Fatalf("expected the error to not contain the secret, got %q", err)
			}

			if !strings.Contains(err.Error(), tt.wantErrContains) {
				t.Fatalf("expected the error to contain %q, got %q", tt.wantErrContains, err)
			}
		})
	}
}

func TestResponseBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", maxIntegrationResponseBodySize+1))
	}))
	defer server.Close()

	response, err := NewClientWithOptions(Options{Timeout: 5 * time.Second}).Get(server.URL)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer response.Body.Close()

	_, err = io.ReadAll(response.Body)
	var limitError *http.MaxBytesError
	if !errors.As(err, &limitError) {
		t.Fatalf("expected MaxBytesError, got %v", err)
	}
	if limitError.Limit != maxIntegrationResponseBodySize {
		t.Fatalf("unexpected response body limit: %d", limitError.Limit)
	}
}

func TestDeclaredResponseBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(maxIntegrationResponseBodySize+1))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	_, err := NewClientWithOptions(Options{Timeout: 5 * time.Second}).Get(server.URL)
	var limitError *http.MaxBytesError
	if !errors.As(err, &limitError) {
		t.Fatalf("expected declared response body limit error, got %v", err)
	}
}

func TestCrossOriginRedirectDropsCredentialHeaders(t *testing.T) {
	targetHeaders := make(chan http.Header, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHeaders <- r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	request, err := http.NewRequest(http.MethodGet, redirector.URL, nil)
	if err != nil {
		t.Fatalf("unable to create request: %v", err)
	}
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("X-Api-Key", "secret")
	request.Header.Set("Referer", redirector.URL+"?token=secret")
	request.Header.Set("X-Request-Mode", "safe")

	response, err := NewClientWithOptions(Options{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("redirect request failed: %v", err)
	}
	response.Body.Close()

	headers := <-targetHeaders
	if headers.Get("Authorization") != "" || headers.Get("X-Api-Key") != "" {
		t.Fatalf("credential headers reached another origin: %v", headers)
	}
	if headers.Get("Referer") != "" {
		t.Fatalf("secret-bearing Referer reached another origin: %q", headers.Get("Referer"))
	}
	if headers.Get("X-Request-Mode") != "safe" {
		t.Fatal("non-sensitive header was not retained")
	}
}

func TestCrossOriginRedirectDoesNotReplayBody(t *testing.T) {
	targetRequests := make(chan struct{}, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetRequests <- struct{}{}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()

	request, err := http.NewRequest(http.MethodPost, redirector.URL, strings.NewReader("secret body"))
	if err != nil {
		t.Fatalf("unable to create request: %v", err)
	}
	_, err = NewClientWithOptions(Options{Timeout: 5 * time.Second}).Do(request)
	if !errors.Is(err, ErrInsecureRedirect) {
		t.Fatalf("expected cross-origin body replay to be rejected, got %v", err)
	}
	select {
	case <-targetRequests:
		t.Fatal("cross-origin target received redirected body")
	default:
	}
}

func TestCredentialSafeRedirectRejectsHTTPSDowngrade(t *testing.T) {
	previous, err := http.NewRequest(http.MethodPost, "https://example.org/api", strings.NewReader("secret"))
	if err != nil {
		t.Fatalf("unable to create source request: %v", err)
	}
	previous.Header.Set("Authorization", "Bearer secret")
	redirected, err := http.NewRequest(http.MethodPost, "http://example.org/api", strings.NewReader("secret"))
	if err != nil {
		t.Fatalf("unable to create redirect request: %v", err)
	}

	if err := credentialSafeRedirect(redirected, []*http.Request{previous}); !errors.Is(err, ErrInsecureRedirect) {
		t.Fatalf("expected HTTPS downgrade rejection, got %v", err)
	}
}

func TestSafeResponseDiagnostic(t *testing.T) {
	body := []byte("bad\x00\nresponse token=secret-token Authorization: Bearer bearer-secret " + strings.Repeat("x", 600))
	diagnostic := SafeResponseDiagnostic(body)
	if strings.ContainsAny(diagnostic, "\x00\n") {
		t.Fatalf("diagnostic contains control characters: %q", diagnostic)
	}
	if len(diagnostic) > 512 {
		t.Fatalf("diagnostic is not bounded: %d", len(diagnostic))
	}
	if strings.Contains(diagnostic, "secret-token") || strings.Contains(diagnostic, "bearer-secret") {
		t.Fatalf("diagnostic retained a secret: %q", diagnostic)
	}
}

func configureIntegrationAllowPrivateNetworksOption(t *testing.T) {
	t.Helper()

	t.Setenv("INTEGRATION_ALLOW_PRIVATE_NETWORKS", "1")

	configParser := config.NewConfigParser()
	parsedOptions, err := configParser.ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf("Unable to configure test options: %v", err)
	}

	previousOptions := config.Opts
	config.Opts = parsedOptions
	t.Cleanup(func() {
		config.Opts = previousOptions
	})
}
