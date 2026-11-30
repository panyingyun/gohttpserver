package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestListModTimeMatchesFile(t *testing.T) {
	srv, root := newTestServer(t)
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/list?path=/", nil)
	rec := httptest.NewRecorder()
	srv.HandleListFiles(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Files []struct {
			Name    string `json:"name"`
			ModTime string `json:"mod_time"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Files) != 1 {
		t.Fatalf("files = %#v", resp.Files)
	}
	parsed, err := time.Parse(time.RFC3339, resp.Files[0].ModTime)
	if err != nil {
		t.Fatalf("mod_time %q: %v", resp.Files[0].ModTime, err)
	}
	if parsed.Unix() != info.ModTime().Unix() {
		t.Fatalf("mod_time %s != file mtime %s", parsed, info.ModTime())
	}
}
