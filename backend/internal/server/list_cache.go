package server

import (
	"container/list"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"gohttpserver/internal/search"
)

const (
	listCacheMaxEntries = 64
	listCacheMaxBytes   = 64 << 20 // 64 MiB
)

type listCacheEntry struct {
	key        string
	body       []byte
	dirModTime time.Time
}

type listLRU struct {
	maxEntries int
	maxBytes   int
	bytes      int
	ll         *list.List
	items      map[string]*list.Element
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

func newListLRU(maxEntries, maxBytes int) *listLRU {
	return &listLRU{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ll:         list.New(),
		items:      make(map[string]*list.Element),
	}
}

func (c *listLRU) get(key string) (listCacheEntry, bool) {
	el, ok := c.items[key]
	if !ok {
		return listCacheEntry{}, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(listCacheEntry), true
}

func (c *listLRU) put(entry listCacheEntry) {
	if el, ok := c.items[entry.key]; ok {
		old := el.Value.(listCacheEntry)
		c.bytes -= len(old.body)
		el.Value = entry
		c.bytes += len(entry.body)
		c.ll.MoveToFront(el)
		c.evict()
		return
	}
	el := c.ll.PushFront(entry)
	c.items[entry.key] = el
	c.bytes += len(entry.body)
	c.evict()
}

func (c *listLRU) delete(key string) {
	el, ok := c.items[key]
	if !ok {
		return
	}
	c.remove(el)
}

func (c *listLRU) evict() {
	for c.ll.Len() > 1 && (c.ll.Len() > c.maxEntries || c.bytes > c.maxBytes) {
		c.remove(c.ll.Back())
	}
}

func (c *listLRU) remove(el *list.Element) {
	entry := el.Value.(listCacheEntry)
	c.ll.Remove(el)
	delete(c.items, entry.key)
	c.bytes -= len(entry.body)
}

func listCacheKey(cleanPath string) string {
	if cleanPath == "." {
		return ""
	}
	return cleanPath
}

// cachedList returns a directory listing from the local LRU cache when the
// directory modification time is unchanged. Concurrent misses share one scan.
func (s *Server) cachedList(cleanPath string) ([]byte, int, error) {
	key := listCacheKey(cleanPath)
	fullPath := filepath.Join(s.rootDir, cleanPath)
	info, err := os.Stat(fullPath)
	if err != nil {
		s.listMu.Lock()
		s.listCache.delete(key)
		s.listMu.Unlock()
		return nil, http.StatusNotFound, err
	}
	if !info.IsDir() {
		return nil, http.StatusBadRequest, fmt.Errorf("not a directory")
	}

	s.listMu.Lock()
	if entry, ok := s.listCache.get(key); ok && entry.dirModTime.Equal(info.ModTime()) {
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
		s.listCache.put(listCacheEntry{key: key, body: body, dirModTime: info.ModTime()})
	} else {
		s.listCache.delete(key)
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
	s.listCache.delete(key)
	s.listCache.delete(parent)
	s.listMu.Unlock()
}
