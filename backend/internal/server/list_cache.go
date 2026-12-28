package server

import (
	"container/list"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"gohttpserver/internal/search"
)

const (
	listCacheMaxEntries = 64
	listCacheMaxBytes   = 64 << 20 // 64 MiB
	defaultListLimit    = 200
	maxListLimit        = 1000
)

type dirRef struct {
	name  string
	isDir bool
}

type listCacheEntry struct {
	key        string
	dirModTime time.Time
	entries    []dirRef
	nbytes     int
}

type listLRU struct {
	maxEntries int
	maxBytes   int
	bytes      int
	ll         *list.List
	items      map[string]*list.Element
}

type listFlight struct {
	done    chan struct{}
	entries []dirRef
	status  int
	err     error
}

type listFile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

type listPayload struct {
	Path   string     `json:"path"`
	Total  int        `json:"total"`
	Offset int        `json:"offset"`
	Limit  int        `json:"limit"`
	Files  []listFile `json:"files"`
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
		c.bytes -= old.nbytes
		el.Value = entry
		c.bytes += entry.nbytes
		c.ll.MoveToFront(el)
		c.evict()
		return
	}
	el := c.ll.PushFront(entry)
	c.items[entry.key] = el
	c.bytes += entry.nbytes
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
	c.bytes -= entry.nbytes
}

func listCacheKey(cleanPath string) string {
	if cleanPath == "." {
		return ""
	}
	return cleanPath
}

func indexBytes(entries []dirRef) int {
	n := 0
	for _, entry := range entries {
		n += len(entry.name) + 1
	}
	return n
}

// parseListWindow reads offset and limit. A missing limit uses the default page size.
func parseListWindow(q url.Values) (int, int, error) {
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return 0, 0, fmt.Errorf("invalid offset")
		}
		offset = n
	}
	limit := defaultListLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, 0, fmt.Errorf("invalid limit")
		}
		if n > maxListLimit {
			n = maxListLimit
		}
		limit = n
	}
	return offset, limit, nil
}

// cachedDirIndex returns the directory name index from the local LRU cache
// when the directory modification time is unchanged. Concurrent misses share one scan.
func (s *Server) cachedDirIndex(cleanPath string) ([]dirRef, int, error) {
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
		entries := entry.entries
		s.listMu.Unlock()
		return entries, http.StatusOK, nil
	}
	if flight, ok := s.listInflight[key]; ok {
		s.listMu.Unlock()
		<-flight.done
		return flight.entries, flight.status, flight.err
	}
	flight := &listFlight{done: make(chan struct{})}
	s.listInflight[key] = flight
	s.listMu.Unlock()

	entries, status, err := s.scanDirIndex(cleanPath)
	flight.entries = entries
	flight.status = status
	flight.err = err

	s.listMu.Lock()
	if err == nil {
		s.listCache.put(listCacheEntry{
			key:        key,
			dirModTime: info.ModTime(),
			entries:    entries,
			nbytes:     indexBytes(entries),
		})
	} else {
		s.listCache.delete(key)
	}
	delete(s.listInflight, key)
	s.listMu.Unlock()
	close(flight.done)

	return entries, status, err
}

func (s *Server) scanDirIndex(cleanPath string) ([]dirRef, int, error) {
	fullPath := filepath.Join(s.rootDir, cleanPath)
	info, err := os.Stat(fullPath)
	if err != nil {
		return nil, http.StatusNotFound, err
	}
	if !info.IsDir() {
		return nil, http.StatusBadRequest, fmt.Errorf("not a directory")
	}

	dirEntries, err := os.ReadDir(fullPath)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	entries := make([]dirRef, 0, len(dirEntries))
	for _, entry := range dirEntries {
		entryPath := filepath.Join(cleanPath, entry.Name())
		if !s.pathACL.IsAllowed(entryPath) {
			continue
		}
		entries = append(entries, dirRef{name: entry.Name(), isDir: entry.IsDir()})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].isDir != entries[j].isDir {
			return entries[i].isDir
		}
		return entries[i].name < entries[j].name
	})
	return entries, http.StatusOK, nil
}

// listPage returns one page of a directory. Only the requested page is stated.
func (s *Server) listPage(cleanPath string, offset, limit int) (listPayload, int, error) {
	refs, status, err := s.cachedDirIndex(cleanPath)
	if err != nil {
		return listPayload{}, status, err
	}

	total := len(refs)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	fullPath := filepath.Join(s.rootDir, cleanPath)
	files := make([]listFile, 0, end-start)
	for _, ref := range refs[start:end] {
		info, err := os.Stat(filepath.Join(fullPath, ref.name))
		if err != nil {
			continue
		}
		files = append(files, listFile{
			Name:    ref.name,
			Path:    filepath.Join(cleanPath, ref.name),
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			ModTime: search.FormatModTime(info.ModTime()),
		})
	}

	return listPayload{
		Path:   cleanPath,
		Total:  total,
		Offset: offset,
		Limit:  limit,
		Files:  files,
	}, http.StatusOK, nil
}

func encodeListPayload(payload listPayload) ([]byte, error) {
	if payload.Files == nil {
		payload.Files = []listFile{}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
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
