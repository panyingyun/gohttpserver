package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	srv := NewServer(root, NewBasicAuth("", ""), NewPathACL(nil, nil))
	return srv, root
}

func postMkdir(srv *Server, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/mkdir", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.HandleMkdir(rec, req)
	return rec
}

func TestHandleMkdirCreatesFolder(t *testing.T) {
	srv, root := newTestServer(t)

	rec := postMkdir(srv, `{"path":"/","name":"docs"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["success"] != true {
		t.Fatalf("success = %v", resp["success"])
	}
	if resp["path"] != "/docs" {
		t.Fatalf("path = %v", resp["path"])
	}

	info, err := os.Stat(filepath.Join(root, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatal("expected directory")
	}
}

func TestHandleMkdirNestedParent(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.Mkdir(filepath.Join(root, "parent"), 0755); err != nil {
		t.Fatal(err)
	}

	rec := postMkdir(srv, `{"path":"/parent","name":"child"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "parent", "child")); err != nil {
		t.Fatal(err)
	}
}

func TestHandleMkdirConflict(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := postMkdir(srv, `{"path":"/","name":"docs"}`); rec.Code != http.StatusOK {
		t.Fatalf("first create status = %d", rec.Code)
	}
	rec := postMkdir(srv, `{"path":"/","name":"docs"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleMkdirRejectsInvalidNames(t *testing.T) {
	srv, root := newTestServer(t)
	names := []string{"", ".", "..", "a/b", `a\b`, "  "}
	for _, name := range names {
		body, err := json.Marshal(map[string]string{"path": "/", "name": name})
		if err != nil {
			t.Fatal(err)
		}
		rec := postMkdir(srv, string(body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("name %q: status = %d, body = %s", name, rec.Code, rec.Body.String())
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no entries, got %d", len(entries))
	}
}

func TestHandleMkdirRejectsTraversal(t *testing.T) {
	srv, root := newTestServer(t)

	rec := postMkdir(srv, `{"path":"../../outside","name":"pwned"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no entries in root, got %d", len(entries))
	}
}

func TestHandleMkdirParentMissing(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := postMkdir(srv, `{"path":"/missing","name":"docs"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleMkdirMethodNotAllowed(t *testing.T) {
	srv, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/mkdir", nil)
	rec := httptest.NewRecorder()
	srv.HandleMkdir(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}
