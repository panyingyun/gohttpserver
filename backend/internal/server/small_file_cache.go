package server

import (
	"fmt"
	"io"
	"os"
	"time"
)

const (
	smallFileMax    = 256 << 10 // 256 KiB
	smallFileBudget = 1 << 30   // 1 GiB
)

type smallFileEntry struct {
	modTime     time.Time
	size        int64
	data        []byte
	contentType string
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
	s.storeFileCacheLocked(fullPath, info, data, "")
	return data, true
}

// cachedResizedImage stores a resized image beside the original file cache.
func (s *Server) cachedResizedImage(key string, info os.FileInfo, build func() ([]byte, string, error)) ([]byte, string, error) {
	s.fileMu.Lock()
	if entry, ok := s.fileCache[key]; ok && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
		data, contentType := entry.data, entry.contentType
		s.fileMu.Unlock()
		return data, contentType, nil
	}
	s.fileMu.Unlock()

	data, contentType, err := build()
	if err != nil {
		return nil, "", err
	}

	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if entry, ok := s.fileCache[key]; ok && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
		return entry.data, entry.contentType, nil
	}
	s.storeFileCacheLocked(key, info, data, contentType)
	return data, contentType, nil
}

func (s *Server) storeFileCacheLocked(key string, info os.FileInfo, data []byte, contentType string) {
	if old, ok := s.fileCache[key]; ok {
		s.fileBytes -= len(old.data)
		delete(s.fileCache, key)
	}
	for s.fileBytes+len(data) > smallFileBudget && len(s.fileCache) > 0 {
		for cachedKey, entry := range s.fileCache {
			s.fileBytes -= len(entry.data)
			delete(s.fileCache, cachedKey)
			break
		}
	}
	s.fileCache[key] = smallFileEntry{
		modTime:     info.ModTime(),
		size:        info.Size(),
		data:        data,
		contentType: contentType,
	}
	s.fileBytes += len(data)
}
