// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui // import "miniflux.app/v2/internal/ui"

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/crypto"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/reader/fetcher"
	"miniflux.app/v2/internal/reader/rewrite"
	"miniflux.app/v2/internal/urllib"
)

const (
	einkImageMaxWidth        = 900
	einkImageMaxHeight       = 1400
	einkImageJPEGQual        = 72
	einkImageMaxEncodedBytes = 20 * 1024 * 1024
	einkImageMaxPixels       = 25_000_000
	einkImageRendition       = "eink-v2:"
)

var errEInkImageTooLarge = errors.New("remote image exceeds the e-ink adaptation limits")

func (h *handler) einkImage(w http.ResponseWriter, r *http.Request) {
	encodedURL := request.RouteStringParam(r, "encodedURL")
	if encodedURL == "" {
		response.HTMLBadRequest(w, r, errors.New("no URL provided"))
		return
	}

	encodedDigest := request.RouteStringParam(r, "encodedDigest")
	decodedDigest, err := base64.URLEncoding.DecodeString(encodedDigest)
	if err != nil {
		response.HTMLBadRequest(w, r, errors.New("unable to decode this digest"))
		return
	}

	decodedURL, err := base64.URLEncoding.DecodeString(encodedURL)
	if err != nil {
		response.HTMLBadRequest(w, r, errors.New("unable to decode this URL"))
		return
	}

	mac := hmac.New(sha256.New, config.Opts.MediaProxyPrivateKey())
	mac.Write([]byte(einkImageRendition))
	mac.Write(decodedURL)
	if !hmac.Equal(decodedDigest, mac.Sum(nil)) {
		response.HTMLForbidden(w, r)
		return
	}

	parsedMediaURL, err := url.Parse(string(decodedURL))
	if err != nil || !parsedMediaURL.IsAbs() || parsedMediaURL.Host == "" || (parsedMediaURL.Scheme != "http" && parsedMediaURL.Scheme != "https") {
		response.HTMLBadRequest(w, r, errors.New("invalid URL provided"))
		return
	}

	mediaURL := string(decodedURL)
	redactedMediaURL := urllib.RedactedURL(mediaURL)
	etag := crypto.HashFromBytes(append([]byte(einkImageRendition), decodedURL...))
	response.NewBuilder(w, r).WithCaching(etag, 72*time.Hour, func(b *response.Builder) {
		requestBuilder := fetcher.NewRequestBuilder().
			WithTimeout(config.Opts.MediaProxyHTTPClientTimeout()).
			WithoutCompression()
		if referer := rewrite.GetRefererForURL(mediaURL); referer != "" {
			requestBuilder = requestBuilder.WithHeader("Referer", referer)
		}
		if ua := r.Header.Get("User-Agent"); ua != "" {
			requestBuilder = requestBuilder.WithHeader("User-Agent", ua)
		}

		resp, err := requestBuilder.ExecuteRequest(mediaURL)
		if err != nil {
			err = urllib.RedactURLInError(err)
			if errors.Is(err, fetcher.ErrPrivateNetworkHost) || errors.Is(err, fetcher.ErrHostnameResolution) {
				slog.Warn("EInkImage: Refused remote resource", slog.String("media_url", redactedMediaURL), slog.Any("error", err))
				response.HTMLForbidden(w, r)
				return
			}
			slog.Warn("EInkImage: Unable to fetch remote resource", slog.String("media_url", redactedMediaURL), slog.Any("error", err))
			http.Redirect(w, r, mediaURL, http.StatusFound)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			slog.Warn("EInkImage: Unexpected response status code", slog.String("media_url", redactedMediaURL), slog.Int("status_code", resp.StatusCode))
			http.Redirect(w, r, mediaURL, http.StatusFound)
			return
		}

		img, err := decodeEInkImage(resp.Body, resp.ContentLength)
		if err != nil {
			slog.Warn("EInkImage: Unable to decode image, falling back to origin", slog.String("media_url", redactedMediaURL), slog.Any("error", err))
			http.Redirect(w, r, mediaURL, http.StatusFound)
			return
		}

		adapted := adaptImageForEInk(img)
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, adapted, &jpeg.Options{Quality: einkImageJPEGQual}); err != nil {
			slog.Warn("EInkImage: Unable to encode adapted image", slog.String("media_url", redactedMediaURL), slog.Any("error", err))
			http.Redirect(w, r, mediaURL, http.StatusFound)
			return
		}

		b.WithStatus(http.StatusOK)
		b.WithHeader("Content-Security-Policy", response.ContentSecurityPolicyForUntrustedContent)
		b.WithHeader("Content-Type", "image/jpeg")
		b.WithBodyAsBytes(encoded.Bytes())
		b.WithoutCompression()
		b.Write()
	})
}

func decodeEInkImage(r io.Reader, contentLength int64) (image.Image, error) {
	return decodeEInkImageWithLimits(r, contentLength, einkImageMaxEncodedBytes, einkImageMaxPixels)
}

func decodeEInkImageWithLimits(r io.Reader, contentLength int64, encodedLimit int64, pixelLimit int64) (image.Image, error) {
	if contentLength > encodedLimit {
		return nil, fmt.Errorf("%w: encoded size exceeds %d bytes", errEInkImageTooLarge, encodedLimit)
	}

	encoded, err := io.ReadAll(io.LimitReader(r, encodedLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read e-ink image: %w", err)
	}
	if int64(len(encoded)) > encodedLimit {
		return nil, fmt.Errorf("%w: encoded size exceeds %d bytes", errEInkImageTooLarge, encodedLimit)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("decode e-ink image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > pixelLimit || int64(cfg.Height) > pixelLimit || int64(cfg.Width)*int64(cfg.Height) > pixelLimit {
		return nil, fmt.Errorf("%w: dimensions %dx%d exceed %d pixels", errEInkImageTooLarge, cfg.Width, cfg.Height, pixelLimit)
	}

	img, _, err := image.Decode(bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("decode e-ink image: %w", err)
	}
	return img, nil
}

func adaptImageForEInk(src image.Image) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return src
	}

	targetWidth, targetHeight := width, height
	if targetWidth > einkImageMaxWidth {
		targetWidth = einkImageMaxWidth
		targetHeight = height * targetWidth / width
	}
	if targetHeight > einkImageMaxHeight {
		targetHeight = einkImageMaxHeight
		targetWidth = width * targetHeight / height
	}
	if targetWidth < 1 {
		targetWidth = 1
	}
	if targetHeight < 1 {
		targetHeight = 1
	}

	resized, ok := src.(*image.RGBA)
	if !ok || targetWidth != width || targetHeight != height {
		resized = image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))
		for i := 0; i < len(resized.Pix); i += 4 {
			resized.Pix[i+0] = 255
			resized.Pix[i+1] = 255
			resized.Pix[i+2] = 255
			resized.Pix[i+3] = 255
		}
		draw.CatmullRom.Scale(resized, resized.Bounds(), src, bounds, draw.Over, nil)
	}

	gray := image.NewGray(resized.Bounds())
	for y := resized.Bounds().Min.Y; y < resized.Bounds().Max.Y; y++ {
		for x := resized.Bounds().Min.X; x < resized.Bounds().Max.X; x++ {
			offset := resized.PixOffset(x, y)
			alpha := uint32(resized.Pix[offset+3])
			white := 255 - alpha
			r := uint32(resized.Pix[offset]) + white
			g := uint32(resized.Pix[offset+1]) + white
			b := uint32(resized.Pix[offset+2]) + white
			// RGBA pixels are premultiplied, so adding the missing white alpha
			// composites transparent pixels onto the e-ink paper background.
			luma := int((299*r + 587*g + 114*b) / 1000)
			// Mild contrast stretch around mid-gray, tuned for e-ink readability.
			luma = 128 + (luma-128)*145/100
			luma = max(0, min(255, luma))
			gray.Pix[gray.PixOffset(x, y)] = uint8(luma)
		}
	}
	return gray
}
