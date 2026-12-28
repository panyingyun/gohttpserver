package server

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoggingMiddlewareRecordsSourceAndMetrics(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	handler := LoggingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		if _, err := w.Write([]byte("hello")); err != nil {
			t.Errorf("write: %v", err)
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/list?path=/imgs&offset=0&limit=200", nil)
	req.RemoteAddr = "10.0.0.2:4321"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.2")
	req.Header.Set("X-Real-IP", "203.0.113.9")
	req.Header.Set("Referer", "https://images.example/?path=/imgs")
	req.Header.Set("Origin", "https://images.example")
	req.Header.Set("User-Agent", "bench-agent")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}
	line := buf.String()
	for _, want := range []string{
		"method=GET",
		`path="/api/list?path=/imgs&offset=0&limit=200"`,
		"status=201",
		"bytes=5",
		"client=203.0.113.9",
		"remote=10.0.0.2:4321",
		`xff="203.0.113.9, 10.0.0.2"`,
		`real_ip="203.0.113.9"`,
		`referer="https://images.example/?path=/imgs"`,
		`origin="https://images.example"`,
		`ua="bench-agent"`,
		"duration=",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("log %q missing %q", line, want)
		}
	}
}

func TestClientIPFallsBackToRemoteAddr(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.8:9999"
	if got := clientIP(req); got != "192.0.2.8" {
		t.Fatalf("clientIP = %q", got)
	}
}
