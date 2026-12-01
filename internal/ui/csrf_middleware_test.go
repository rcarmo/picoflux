// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/model"
)

func TestCSRFMiddlewareChecksHeaderBeforeParsingBody(t *testing.T) {
	session, _ := model.NewWebSession("test", "127.0.0.1")
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := newCSRFMiddleware("").handle(next)

	r := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(strings.Repeat("x", 1024)))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-Csrf-Token", session.CSRF())
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 8)
	r = r.WithContext(context.WithValue(r.Context(), request.WebSessionContextKey, session))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("valid header should avoid parsing the body, got %d: %s", w.Code, w.Body)
	}
}

func TestCSRFMiddlewareAcceptsFormToken(t *testing.T) {
	session, _ := model.NewWebSession("test", "127.0.0.1")
	values := url.Values{"csrf": {session.CSRF()}}
	r := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = r.WithContext(context.WithValue(r.Context(), request.WebSessionContextKey, session))
	w := httptest.NewRecorder()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	newCSRFMiddleware("").handle(next).ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204: %s", w.Code, w.Body)
	}
}

func TestCSRFMiddlewareAcceptsMultipartTokenAndRemovesScratch(t *testing.T) {
	session, _ := model.NewWebSession("test", "127.0.0.1")
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("csrf", session.CSRF()); err != nil {
		t.Fatal(err)
	}
	file, err := writer.CreateFormFile("file", "feeds.opml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(strings.Repeat("x", (1<<20)+1))); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodPost, "/upload", &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r = r.WithContext(context.WithValue(r.Context(), request.WebSessionContextKey, session))
	w := httptest.NewRecorder()
	var uploadedHeader *multipart.FileHeader
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, uploadedHeader, err = r.FormFile("file")
		if err != nil {
			t.Errorf("downstream handler could not open upload: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	newCSRFMiddleware("").handle(next).ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204: %s", w.Code, w.Body)
	}
	if uploadedHeader == nil {
		t.Fatal("downstream handler did not receive the multipart file")
	}
	if file, err := uploadedHeader.Open(); err == nil {
		file.Close()
		t.Fatal("multipart scratch file remained after the request")
	}
}

func TestCSRFMiddlewareRejectsLargeFormWith413(t *testing.T) {
	session, _ := model.NewWebSession("test", "127.0.0.1")
	values := url.Values{"csrf": {"invalid"}, "padding": {strings.Repeat("x", 1024)}}
	r := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 8)
	r = r.WithContext(context.WithValue(r.Context(), request.WebSessionContextKey, session))
	w := httptest.NewRecorder()

	newCSRFMiddleware("").handle(http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d, want 413: %s", w.Code, w.Body)
	}
}
