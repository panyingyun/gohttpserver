package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSmallImageUsesETagAndCache(t *testing.T) {
	srv, root := newTestServer(t)
	path := filepath.Join(root, "dot.png")
	if err := os.WriteFile(path, []byte("png-bytes"), 0644); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/download/dot.png", nil)
	rec := httptest.NewRecorder()
	srv.HandleDownload(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "png-bytes" {
		t.Fatalf("body = %q", rec.Body.String())
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	if rec.Header().Get("Cache-Control") == "" {
		t.Fatal("missing Cache-Control")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/download/dot.png", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	srv.HandleDownload(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("conditional status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("304 body = %q", rec.Body.String())
	}

	if err := os.WriteFile(path, []byte("png-updated"), 0644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/download/dot.png", nil)
	rec = httptest.NewRecorder()
	srv.HandleDownload(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "png-updated" {
		t.Fatalf("updated status = %d body = %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") == etag {
		t.Fatal("ETag did not change after file update")
	}
}
