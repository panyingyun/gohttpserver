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

func postRename(srv *Server, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/rename", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.HandleRename(rec, req)
	return rec
}

func TestHandleRenameFolder(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.Mkdir(filepath.Join(root, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "a.txt"), []byte("hi"), 0644); err != nil {
		t.Fatal(err)
	}

	rec := postRename(srv, `{"path":"/docs","name":"notes"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["path"] != "/notes" || resp["name"] != "notes" {
		t.Fatalf("response = %v", resp)
	}
	if _, err := os.Stat(filepath.Join(root, "docs")); !os.IsNotExist(err) {
		t.Fatal("old folder still exists")
	}
	data, err := os.ReadFile(filepath.Join(root, "notes", "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hi" {
		t.Fatalf("file content = %q", data)
	}
}

func TestHandleRenameNested(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.MkdirAll(filepath.Join(root, "parent", "child"), 0755); err != nil {
		t.Fatal(err)
	}
	rec := postRename(srv, `{"path":"/parent/child","name":"kid"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "parent", "kid")); err != nil {
		t.Fatal(err)
	}
}

func TestHandleRenameConflict(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.Mkdir(filepath.Join(root, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "notes"), 0755); err != nil {
		t.Fatal(err)
	}
	rec := postRename(srv, `{"path":"/docs","name":"notes"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleRenameRejectsInvalidNames(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.Mkdir(filepath.Join(root, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	names := []string{"", ".", "..", "a/b", `a\b`, "  "}
	for _, name := range names {
		body, err := json.Marshal(map[string]string{"path": "/docs", "name": name})
		if err != nil {
			t.Fatal(err)
		}
		rec := postRename(srv, string(body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("name %q: status = %d, body = %s", name, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
}

func TestHandleRenameRejectsTraversal(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.Mkdir(filepath.Join(root, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	rec := postRename(srv, `{"path":"../../outside","name":"pwned"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
}

func TestHandleRenameMissingAndFile(t *testing.T) {
	srv, root := newTestServer(t)
	rec := postRename(srv, `{"path":"/missing","name":"docs"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	rec = postRename(srv, `{"path":"/a.txt","name":"b.txt"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("file status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleRenameRootAndMethod(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := postRename(srv, `{"path":"/","name":"root"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("root status = %d, body = %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/rename", nil)
	rec = httptest.NewRecorder()
	srv.HandleRename(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method status = %d", rec.Code)
	}
}
