package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeTestPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}

func imageSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height
}

func TestDownloadResizesToRequestedBox(t *testing.T) {
	srv, root := newTestServer(t)
	writeTestPNG(t, filepath.Join(root, "photo.png"), 128, 128)

	req := httptest.NewRequest(http.MethodGet, "/api/download/photo.png?w=64&h=80", nil)
	rec := httptest.NewRecorder()
	srv.HandleDownload(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("content-type = %q", rec.Header().Get("Content-Type"))
	}
	width, height := imageSize(t, rec.Body.Bytes())
	if width != 64 || height != 64 {
		t.Fatalf("size = %dx%d, want 64x64", width, height)
	}

	plain := httptest.NewRequest(http.MethodGet, "/api/download/photo.png", nil)
	plainRec := httptest.NewRecorder()
	srv.HandleDownload(plainRec, plain)
	width, height = imageSize(t, plainRec.Body.Bytes())
	if width != 128 || height != 128 {
		t.Fatalf("original size = %dx%d", width, height)
	}
}

func TestDownloadResizeInvalidSizeReturnsOriginal(t *testing.T) {
	srv, root := newTestServer(t)
	writeTestPNG(t, filepath.Join(root, "photo.png"), 128, 128)
	for _, rawURL := range []string{
		"/api/download/photo.png?w=-1&h=64",
		"/api/download/photo.png?w=32&h=64",
		"/api/download/photo.png?w=200&h=64",
		"/api/download/photo.png?w=abc",
	} {
		req := httptest.NewRequest(http.MethodGet, rawURL, nil)
		rec := httptest.NewRecorder()
		srv.HandleDownload(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", rawURL, rec.Code, rec.Body.String())
		}
		width, height := imageSize(t, rec.Body.Bytes())
		if width != 128 || height != 128 {
			t.Fatalf("%s size = %dx%d, want original 128x128", rawURL, width, height)
		}
	}
}

func TestFitImageSize(t *testing.T) {
	w, h := fitImageSize(960, 960, 240, 320)
	if w != 240 || h != 240 {
		t.Fatalf("square fit = %dx%d", w, h)
	}
	w, h = fitImageSize(960, 480, 240, 0)
	if w != 240 || h != 120 {
		t.Fatalf("width only = %dx%d", w, h)
	}
	w, h = fitImageSize(100, 50, 400, 400)
	if w != 100 || h != 50 {
		t.Fatalf("no upscale = %dx%d", w, h)
	}
}
