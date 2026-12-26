package server

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func listNames(t *testing.T, srv *Server, path string) []string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/list?path="+path, nil)
	rec := httptest.NewRecorder()
	srv.HandleListFiles(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(resp.Files))
	for _, file := range resp.Files {
		names = append(names, file.Name)
	}
	return names
}

func TestListCacheAndInvalidation(t *testing.T) {
	srv, root := newTestServer(t)
	if names := listNames(t, srv, "/"); len(names) != 0 {
		t.Fatalf("expected empty listing, got %v", names)
	}

	if err := os.WriteFile(filepath.Join(root, "hidden.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if names := listNames(t, srv, "/"); len(names) != 0 {
		t.Fatalf("cached listing should stay empty, got %v", names)
	}

	srv.invalidateListCache("hidden.txt")
	names := listNames(t, srv, "/")
	if len(names) != 1 || names[0] != "hidden.txt" {
		t.Fatalf("listing after invalidation = %v", names)
	}
}

func TestGzipListResponse(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}

	handler := GzipJSONMiddleware(http.HandlerFunc(srv.HandleListFiles))
	req := httptest.NewRequest(http.MethodGet, "/api/list?path=/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("content-encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	body, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Files) != 1 || resp.Files[0].Name != "a.txt" {
		t.Fatalf("files = %#v", resp.Files)
	}
}
