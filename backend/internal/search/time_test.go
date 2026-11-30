package search

import (
	"testing"
	"time"
)

func TestFormatModTimeUTC(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Date(2026, 11, 30, 11, 43, 5, 0, loc)
	got := FormatModTime(local)
	if got != "2026-11-30T03:43:05Z" {
		t.Fatalf("FormatModTime = %s", got)
	}
	parsed, err := time.Parse(time.RFC3339, got)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Equal(local) {
		t.Fatalf("parsed %v != %v", parsed, local)
	}
}
