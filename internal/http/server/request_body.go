// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"io"
	"net/http"
	"os"
)

const (
	maxRequestHeaderBytes         = 64 << 10
	defaultRequestBodyLimit int64 = 1 << 20 // 1 MiB
	loginRequestBodyLimit   int64 = 64 << 10
	opmlRequestBodyLimit    int64 = 32 << 20
	inlineRequestBodyLimit  int64 = 1 << 20
)

func limitRequestBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		limit := requestBodyLimit(r.URL.Path)
		if r.ContentLength > limit {
			closeRequestBody(r)
			http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		if r.Body == nil {
			next.ServeHTTP(w, r)
			return
		}

		if limit <= inlineRequestBodyLimit {
			data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
			closeRequestBody(r)
			if err != nil {
				http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
				return
			}
			if int64(len(data)) > limit {
				http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
			r.ContentLength = int64(len(data))
			next.ServeHTTP(w, r)
			return
		}

		file, err := os.CreateTemp("", "picoflux-request-body-*")
		if err != nil {
			closeRequestBody(r)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		cleanup := func() {
			name := file.Name()
			_ = file.Close()
			_ = os.Remove(name)
		}
		written, copyErr := io.CopyN(file, r.Body, limit+1)
		closeRequestBody(r)
		if copyErr != nil && copyErr != io.EOF {
			cleanup()
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		if written > limit {
			cleanup()
			http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			cleanup()
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		r.Body = file
		r.ContentLength = written
		defer cleanup()
		next.ServeHTTP(w, r)
	})
}

func closeRequestBody(r *http.Request) {
	if r.Body != nil {
		_ = r.Body.Close()
	}
}

func requestBodyLimit(path string) int64 {
	switch path {
	case "/login":
		return loginRequestBodyLimit
	case "/upload", "/v1/import":
		return opmlRequestBodyLimit
	default:
		return defaultRequestBodyLimit
	}
}
