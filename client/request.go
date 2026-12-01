// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package client // import "miniflux.app/v2/client"

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	userAgent      = "Miniflux Client Library"
	defaultTimeout = 80 * time.Second
)

// List of exposed errors.
var (
	ErrNotAuthorized = errors.New("miniflux: unauthorized (bad credentials)")
	ErrForbidden     = errors.New("miniflux: access forbidden")
	ErrServerError   = errors.New("miniflux: internal server error")
	ErrNotFound      = errors.New("miniflux: resource not found")
	ErrBadRequest    = errors.New("miniflux: bad request")
	ErrEmptyEndpoint = errors.New("miniflux: empty endpoint provided")
)

type errorResponse struct {
	ErrorMessage string `json:"error_message"`
}

type request struct {
	endpoint string
	username string
	password string
	apiKey   string
	client   *http.Client
}

func (r *request) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	return r.execute(ctx, http.MethodGet, path, nil)
}

func (r *request) Post(ctx context.Context, path string, data any) (io.ReadCloser, error) {
	return r.execute(ctx, http.MethodPost, path, data)
}

func (r *request) PostFile(ctx context.Context, path string, f io.ReadCloser) (io.ReadCloser, error) {
	return r.execute(ctx, http.MethodPost, path, f)
}

func (r *request) Put(ctx context.Context, path string, data any) (io.ReadCloser, error) {
	return r.execute(ctx, http.MethodPut, path, data)
}

func (r *request) Delete(ctx context.Context, path string) error {
	return discardResponse(r.execute(ctx, http.MethodDelete, path, nil))
}

func discardResponse(body io.ReadCloser, err error) error {
	if body != nil {
		closeErr := body.Close()
		if err == nil {
			return closeErr
		}
	}
	return err
}

func (r *request) execute(
	ctx context.Context,
	method string,
	path string,
	data any,
) (io.ReadCloser, error) {
	if r.endpoint == "" {
		return nil, ErrEmptyEndpoint
	}
	if r.endpoint[len(r.endpoint)-1:] == "/" {
		r.endpoint = r.endpoint[:len(r.endpoint)-1]
	}

	u, err := url.Parse(r.endpoint + path)
	if err != nil {
		return nil, err
	}

	var body io.Reader
	if data != nil {
		if reader, ok := data.(io.ReadCloser); ok {
			body = reader
		} else {
			payload, err := json.Marshal(data)
			if err != nil {
				return nil, fmt.Errorf("miniflux: unable to marshal request payload: %w", err)
			}
			body = bytes.NewReader(payload)
		}
	}

	request, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}

	request.Header = r.buildHeaders()

	if r.username != "" && r.password != "" {
		request.SetBasicAuth(r.username, r.password)
	}

	client := r.client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := safeClient(client, u, r.username != "" || r.password != "" || r.apiKey != "").Do(request)
	if err != nil {
		return nil, err
	}

	if response.StatusCode >= 200 && response.StatusCode < 300 {
		if response.StatusCode == http.StatusNoContent {
			response.Body.Close()
			return nil, nil
		}
		return response.Body, nil
	}

	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized:
		return nil, ErrNotAuthorized
	case http.StatusForbidden:
		return nil, ErrForbidden
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusInternalServerError:
		var resp errorResponse
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&resp); err != nil {
			return nil, ErrServerError
		}
		return nil, errors.New("miniflux: internal server error: " + resp.ErrorMessage)
	case http.StatusBadRequest:
		var resp errorResponse
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&resp); err != nil {
			return nil, fmt.Errorf("%w (%v)", ErrBadRequest, err)
		}
		return nil, fmt.Errorf("%w (%s)", ErrBadRequest, resp.ErrorMessage)
	default:
		return nil, fmt.Errorf("miniflux: unexpected HTTP status %d (%s)", response.StatusCode, http.StatusText(response.StatusCode))
	}
}

func (r *request) buildHeaders() http.Header {
	headers := make(http.Header)
	headers.Add("User-Agent", userAgent)
	headers.Add("Content-Type", "application/json")
	headers.Add("Accept", "application/json")
	if r.apiKey != "" {
		headers.Add("X-Auth-Token", r.apiKey)
	}
	return headers
}

func safeClient(base *http.Client, requestURL *url.URL, authenticated bool) *http.Client {
	client := *base
	if !authenticated {
		return &client
	}

	redirectPolicy := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !sameOrigin(requestURL, req.URL) {
			return errors.New("miniflux: refusing authenticated redirect to a different origin")
		}
		if redirectPolicy != nil {
			return redirectPolicy(req, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &client
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
