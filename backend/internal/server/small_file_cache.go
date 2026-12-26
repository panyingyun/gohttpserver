package server

import (
	"fmt"
	"io"
	"os"
	"time"
)

const (
	smallFileMax   = 256 << 10 // 256 KiB
	smallFileBudget = 1 << 30 // 1 GiB
)

type smallFileEntry struct {
	modTime time.Time
	size    int64
	data    []byte
}

func fileETag(info os.FileInfo) string {
	return fmt.Sprintf(`"%x-%x"`, info.Size(), info.ModTime().UnixNano())
}

// cachedSmallFile returns file bytes from memory when the cached copy still
// matches size and modification time. The first read loads the file from disk.
func (s *Server) cachedSmallFile(fullPath string, info os.FileInfo, file *os.File) ([]byte, bool) {
	s.fileMu.Lock()
	if entry, ok := s.fileCache[fullPath]; ok && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
		data := entry.data
		s.fileMu.Unlock()
		return data, true
	}
	s.fileMu.Unlock()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, false
	}
	if int64(len(data)) != info.Size() {
		return data, true
	}

	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if entry, ok := s.fileCache[fullPath]; ok && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
		return entry.data, true
	}
	if old, ok := s.fileCache[fullPath]; ok {
		s.fileBytes -= len(old.data)
		delete(s.fileCache, fullPath)
	}
	for s.fileBytes+len(data) > smallFileBudget && len(s.fileCache) > 0 {
		for key, entry := range s.fileCache {
			s.fileBytes -= len(entry.data)
			delete(s.fileCache, key)
			break
		}
	}
	s.fileCache[fullPath] = smallFileEntry{
		modTime: info.ModTime(),
		size:    info.Size(),
		data:    data,
	}
	s.fileBytes += len(data)
	return data, true
}
