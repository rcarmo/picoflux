package ui

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/crypto"
)

func BenchmarkAdaptImageForEInk(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 900, 700))
	for i := range src.Pix {
		src.Pix[i] = byte(i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		adaptImageForEInk(src)
	}
}

func expectedEInkValue(src *image.RGBA, x, y int) int {
	offset := src.PixOffset(x, y)
	alpha := uint32(src.Pix[offset+3])
	white := 255 - alpha
	r := uint32(src.Pix[offset]) + white
	g := uint32(src.Pix[offset+1]) + white
	blue := uint32(src.Pix[offset+2]) + white
	value := int((299*r + 587*g + 114*blue) / 1000)
	value = 128 + (value-128)*145/100
	return max(0, min(255, value))
}

// Compare the direct pixel path with the established interface-based luma
// formula, including non-zero image origins and premultiplied alpha.
func TestEInkDirectPixelConversion(t *testing.T) {
	src := image.NewRGBA(image.Rect(7, 9, 37, 29))
	for i := range src.Pix {
		src.Pix[i] = byte(i)
	}
	got := adaptImageForEInk(src)
	for y := src.Bounds().Min.Y; y < src.Bounds().Max.Y; y++ {
		for x := src.Bounds().Min.X; x < src.Bounds().Max.X; x++ {
			want := expectedEInkValue(src, x, y)
			value, _, _, _ := got.At(x, y).RGBA()
			if int(value>>8) != want {
				t.Fatalf("pixel (%d,%d): got %d want %d", x, y, value>>8, want)
			}
		}
	}
}

func TestEInkSubimageStride(t *testing.T) {
	parent := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for i := range parent.Pix {
		parent.Pix[i] = byte(i * 7)
	}
	src := parent.SubImage(image.Rect(11, 13, 39, 31)).(*image.RGBA)
	got := adaptImageForEInk(src)
	for y := src.Bounds().Min.Y; y < src.Bounds().Max.Y; y++ {
		for x := src.Bounds().Min.X; x < src.Bounds().Max.X; x++ {
			want := expectedEInkValue(src, x, y)
			value, _, _, _ := got.At(x, y).RGBA()
			if int(value>>8) != want {
				t.Fatalf("pixel (%d,%d): got %d want %d", x, y, value>>8, want)
			}
		}
	}
}

func TestEInkValidConditionalRequestSkipsRemoteFetch(t *testing.T) {
	previousConfig := config.Opts
	t.Cleanup(func() { config.Opts = previousConfig })
	t.Setenv("MEDIA_PROXY_PRIVATE_KEY", "eink-test-key")
	var err error
	config.Opts, err = config.NewConfigParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatal(err)
	}

	mediaURL := []byte("https://example.invalid/image.png")
	mac := hmac.New(sha256.New, config.Opts.MediaProxyPrivateKey())
	mac.Write([]byte(einkImageRendition))
	mac.Write(mediaURL)
	request := httptest.NewRequest(http.MethodGet, "/eink-image", nil)
	request.SetPathValue("encodedDigest", base64.URLEncoding.EncodeToString(mac.Sum(nil)))
	request.SetPathValue("encodedURL", base64.URLEncoding.EncodeToString(mediaURL))
	request.Header.Set("If-None-Match", `"`+crypto.HashFromBytes(append([]byte(einkImageRendition), mediaURL...))+`"`)
	response := httptest.NewRecorder()

	new(handler).einkImage(response, request)

	if response.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotModified)
	}
}

func TestEInkMismatchedValidatorFetchesAndSetsCacheHeaders(t *testing.T) {
	previousConfig := config.Opts
	t.Cleanup(func() { config.Opts = previousConfig })
	t.Setenv("MEDIA_PROXY_PRIVATE_KEY", "eink-test-key")
	t.Setenv("FETCHER_ALLOW_PRIVATE_NETWORKS", "1")
	var err error
	config.Opts, err = config.NewConfigParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatal(err)
	}

	var hits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		if err := png.Encode(w, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
			t.Errorf("encode fixture: %v", err)
		}
	}))
	defer origin.Close()

	mediaURL := []byte(origin.URL + "/image.png")
	mac := hmac.New(sha256.New, config.Opts.MediaProxyPrivateKey())
	mac.Write([]byte(einkImageRendition))
	mac.Write(mediaURL)
	request := httptest.NewRequest(http.MethodGet, "/eink-image", nil)
	request.SetPathValue("encodedDigest", base64.URLEncoding.EncodeToString(mac.Sum(nil)))
	request.SetPathValue("encodedURL", base64.URLEncoding.EncodeToString(mediaURL))
	request.Header.Set("If-None-Match", `"not-the-current-rendition"`)
	response := httptest.NewRecorder()

	new(handler).einkImage(response, request)

	if got := hits.Load(); got != 1 {
		t.Fatalf("remote hits = %d, want 1", got)
	}
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("ETag"); got != `"`+crypto.HashFromBytes(append([]byte(einkImageRendition), mediaURL...))+`"` {
		t.Fatalf("unexpected ETag %q", got)
	}
	if got := response.Header().Get("Cache-Control"); got != "public, max-age=259200, immutable" {
		t.Fatalf("unexpected Cache-Control %q", got)
	}
	if got := response.Header().Get("Expires"); got == "" {
		t.Fatal("missing Expires header")
	}
	if got := response.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("content type = %q, want image/jpeg", got)
	}
}

func TestEInkInvalidSignatureIsCheckedBeforeConditionalRequest(t *testing.T) {
	previousConfig := config.Opts
	t.Cleanup(func() { config.Opts = previousConfig })
	t.Setenv("MEDIA_PROXY_PRIVATE_KEY", "eink-test-key")
	var err error
	config.Opts, err = config.NewConfigParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatal(err)
	}

	mediaURL := []byte("https://example.invalid/image.png")
	request := httptest.NewRequest(http.MethodGet, "/eink-image", nil)
	request.SetPathValue("encodedDigest", base64.URLEncoding.EncodeToString(make([]byte, sha256.Size)))
	request.SetPathValue("encodedURL", base64.URLEncoding.EncodeToString(mediaURL))
	request.Header.Set("If-None-Match", "*")
	response := httptest.NewRecorder()

	new(handler).einkImage(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
}

func TestEInkTransparentImageUsesWhiteBackground(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	got := adaptImageForEInk(src)
	value, _, _, _ := got.At(0, 0).RGBA()
	if value>>8 != 255 {
		t.Fatalf("transparent pixel rendered as %d, want white", value>>8)
	}
}

func TestEInkResizedTransparentImageUsesWhiteBackground(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, einkImageMaxWidth+1, 1))
	got := adaptImageForEInk(src)
	value, _, _, _ := got.At(0, 0).RGBA()
	if value>>8 != 255 {
		t.Fatalf("resized transparent pixel rendered as %d, want white", value>>8)
	}
}

func TestDecodeEInkImageRejectsDeclaredEncodedSize(t *testing.T) {
	_, err := decodeEInkImageWithLimits(bytes.NewReader(nil), 9, 8, 100)
	if !errors.Is(err, errEInkImageTooLarge) {
		t.Fatalf("got %v, want encoded-size limit error", err)
	}
}

func TestDecodeEInkImageRejectsStreamingEncodedSize(t *testing.T) {
	_, err := decodeEInkImageWithLimits(bytes.NewReader(make([]byte, 9)), -1, 8, 100)
	if !errors.Is(err, errEInkImageTooLarge) {
		t.Fatalf("got %v, want encoded-size limit error", err)
	}
}

func TestDecodeEInkImageRejectsPixelBudget(t *testing.T) {
	var encoded bytes.Buffer
	wide := image.NewRGBA(image.Rect(0, 0, 5, 5))
	if err := png.Encode(&encoded, wide); err != nil {
		t.Fatal(err)
	}
	_, err := decodeEInkImageWithLimits(&encoded, -1, int64(encoded.Len()+1), 24)
	if !errors.Is(err, errEInkImageTooLarge) {
		t.Fatalf("got %v, want pixel limit error", err)
	}
}

func TestDecodeEInkImageAcceptsBoundedImage(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}

	img, err := decodeEInkImageWithLimits(bytes.NewReader(encoded.Bytes()), int64(encoded.Len()), int64(encoded.Len()), 6)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds(); got.Dx() != 2 || got.Dy() != 3 {
		t.Fatalf("decoded bounds = %v, want 2x3", got)
	}
}
