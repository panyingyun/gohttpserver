package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"gohttpserver/internal/search"
)

const listCacheTTL = 3 * time.Second

type listCacheEntry struct {
	expires time.Time
	body    []byte
}

type listFlight struct {
	done   chan struct{}
	body   []byte
	status int
	err    error
}

type listFile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

type listPayload struct {
	Path  string     `json:"path"`
	Files []listFile `json:"files"`
}

func listCacheKey(cleanPath string) string {
	if cleanPath == "." {
		return ""
	}
	return cleanPath
}

// cachedList returns a directory listing, sharing one filesystem scan across
// concurrent requests and reusing the result for a short time.
func (s *Server) cachedList(cleanPath string) ([]byte, int, error) {
	key := listCacheKey(cleanPath)

	s.listMu.Lock()
	if entry, ok := s.listCache[key]; ok && time.Now().Before(entry.expires) {
		body := entry.body
		s.listMu.Unlock()
		return body, http.StatusOK, nil
	}
	if flight, ok := s.listInflight[key]; ok {
		s.listMu.Unlock()
		<-flight.done
		return flight.body, flight.status, flight.err
	}
	flight := &listFlight{done: make(chan struct{})}
	s.listInflight[key] = flight
	s.listMu.Unlock()

	body, status, err := s.scanList(cleanPath)
	flight.body = body
	flight.status = status
	flight.err = err

	s.listMu.Lock()
	if err == nil {
		s.listCache[key] = listCacheEntry{expires: time.Now().Add(listCacheTTL), body: body}
	}
	delete(s.listInflight, key)
	s.listMu.Unlock()
	close(flight.done)

	return body, status, err
}

func (s *Server) scanList(cleanPath string) ([]byte, int, error) {
	fullPath := filepath.Join(s.rootDir, cleanPath)
	info, err := os.Stat(fullPath)
	if err != nil {
		return nil, http.StatusNotFound, err
	}
	if !info.IsDir() {
		return nil, http.StatusBadRequest, fmt.Errorf("not a directory")
	}

	entries, err := os.ReadDir(fullPath)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	files := make([]listFile, 0, len(entries))
	for _, entry := range entries {
		entryInfo, err := entry.Info()
		if err != nil {
			continue
		}
		entryPath := filepath.Join(cleanPath, entry.Name())
		if !s.pathACL.IsAllowed(entryPath) {
			continue
		}
		files = append(files, listFile{
			Name:    entry.Name(),
			Path:    entryPath,
			IsDir:   entry.IsDir(),
			Size:    entryInfo.Size(),
			ModTime: search.FormatModTime(entryInfo.ModTime()),
		})
	}

	body, err := json.Marshal(listPayload{Path: cleanPath, Files: files})
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	body = append(body, '\n')
	return body, http.StatusOK, nil
}

// invalidateListCache drops cached listings affected by a write under cleanPath.
func (s *Server) invalidateListCache(cleanPath string) {
	key := listCacheKey(cleanPath)
	parent := listCacheKey(filepath.Dir(key))
	if parent == "." {
		parent = ""
	}

	s.listMu.Lock()
	delete(s.listCache, key)
	delete(s.listCache, parent)
	s.listMu.Unlock()
}
