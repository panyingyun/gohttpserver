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
	if names := listNames(t, srv, "/"); len(names) != 0 {
		t.Fatalf("cached listing should stay empty, got %v", names)
	}

	if err := os.WriteFile(filepath.Join(root, "hidden.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	names := listNames(t, srv, "/")
	if len(names) != 1 || names[0] != "hidden.txt" {
		t.Fatalf("listing after directory change = %v", names)
	}

	if err := os.WriteFile(filepath.Join(root, "later.txt"), []byte("y"), 0644); err != nil {
		t.Fatal(err)
	}
	srv.invalidateListCache("later.txt")
	names = listNames(t, srv, "/")
	if len(names) != 2 {
		t.Fatalf("listing after invalidation = %v", names)
	}
}

func TestListLRUEvictsLeastRecentlyUsed(t *testing.T) {
	cache := newListLRU(2, 1<<20)
	cache.put(listCacheEntry{key: "a", nbytes: 1})
	cache.put(listCacheEntry{key: "b", nbytes: 1})
	if _, ok := cache.get("a"); !ok {
		t.Fatal("expected a to stay cached")
	}
	cache.put(listCacheEntry{key: "c", nbytes: 1})
	if _, ok := cache.get("b"); ok {
		t.Fatal("expected b to be evicted")
	}
	if _, ok := cache.get("a"); !ok {
		t.Fatal("expected a to remain")
	}
	if _, ok := cache.get("c"); !ok {
		t.Fatal("expected c to be cached")
	}
}

func TestListLRUEvictsWhenOverByteBudget(t *testing.T) {
	cache := newListLRU(8, 4)
	cache.put(listCacheEntry{key: "a", nbytes: 2})
	cache.put(listCacheEntry{key: "b", nbytes: 2})
	cache.put(listCacheEntry{key: "c", nbytes: 2})
	if _, ok := cache.get("a"); ok {
		t.Fatal("expected a to be evicted by the byte budget")
	}
	if cache.bytes > 4 {
		t.Fatalf("cache bytes = %d", cache.bytes)
	}
}

func TestListPagination(t *testing.T) {
	srv, root := newTestServer(t)
	for _, name := range []string{"c.txt", "a.txt", "b.txt", "e.txt", "d.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/list?path=/&offset=2&limit=2", nil)
	rec := httptest.NewRecorder()
	srv.HandleListFiles(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Total  int `json:"total"`
		Offset int `json:"offset"`
		Limit  int `json:"limit"`
		Files  []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Total != 5 || resp.Offset != 2 || resp.Limit != 2 {
		t.Fatalf("page meta = %+v", resp)
	}
	if len(resp.Files) != 2 || resp.Files[0].Name != "c.txt" || resp.Files[1].Name != "d.txt" {
		t.Fatalf("page files = %#v", resp.Files)
	}

	bad := httptest.NewRequest(http.MethodGet, "/api/list?path=/&offset=-1", nil)
	badRec := httptest.NewRecorder()
	srv.HandleListFiles(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid offset status = %d", badRec.Code)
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
