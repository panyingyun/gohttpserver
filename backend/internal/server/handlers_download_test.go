package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContentDisposition(t *testing.T) {
	cases := []struct {
		name   string
		ctype  string
		inline bool
	}{
		{"photo.PNG", "image/png", true},
		{"doc.PDF", "application/pdf", true},
		{"clip.mp4", "video/mp4", true},
		{"notes.txt", "text/plain; charset=utf-8", true},
		{"page.html", "text/html; charset=utf-8", true},
		{"archive.zip", "", false},
		{"blob.bin", "application/octet-stream", false},
		{"noext", "application/octet-stream", false},
	}
	for _, tc := range cases {
		ctype, inline := contentDisposition(tc.name)
		if inline != tc.inline {
			t.Errorf("%s inline = %v, want %v", tc.name, inline, tc.inline)
		}
		if tc.ctype != "" && ctype != tc.ctype {
			t.Errorf("%s type = %q, want %q", tc.name, ctype, tc.ctype)
		}
		if ctype == "" {
			t.Errorf("%s type is empty", tc.name)
		}
	}
}

func TestHandleDownloadInlineAndAttachment(t *testing.T) {
	srv, root := newTestServer(t)
	if err := os.WriteFile(filepath.Join(root, "a.pdf"), []byte("%PDF-1.4\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.zip"), []byte("PK"), 0644); err != nil {
		t.Fatal(err)
	}

	pdfReq := httptest.NewRequest(http.MethodGet, "/api/download/a.pdf", nil)
	pdfRec := httptest.NewRecorder()
	srv.HandleDownload(pdfRec, pdfReq)
	if pdfRec.Code != http.StatusOK {
		t.Fatalf("pdf status = %d, body = %s", pdfRec.Code, pdfRec.Body.String())
	}
	if pdfRec.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("pdf content-type = %q", pdfRec.Header().Get("Content-Type"))
	}
	if !strings.HasPrefix(pdfRec.Header().Get("Content-Disposition"), "inline;") {
		t.Fatalf("pdf disposition = %q", pdfRec.Header().Get("Content-Disposition"))
	}

	zipReq := httptest.NewRequest(http.MethodGet, "/api/download/a.zip", nil)
	zipRec := httptest.NewRecorder()
	srv.HandleDownload(zipRec, zipReq)
	if zipRec.Code != http.StatusOK {
		t.Fatalf("zip status = %d, body = %s", zipRec.Code, zipRec.Body.String())
	}
	if !strings.HasPrefix(zipRec.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("zip disposition = %q", zipRec.Header().Get("Content-Disposition"))
	}
	if zipRec.Header().Get("Content-Type") == "application/pdf" {
		t.Fatal("zip was served as pdf")
	}
}
