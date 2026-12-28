package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gohttpserver/internal/archive"
	"gohttpserver/internal/search"
)

// Server holds server configuration and dependencies
type Server struct {
	rootDir   string
	basicAuth *BasicAuth
	pathACL   *PathACL

	listMu       sync.Mutex
	listCache    *listLRU
	listInflight map[string]*listFlight

	fileMu    sync.Mutex
	fileCache map[string]smallFileEntry
	fileBytes int
}

// NewServer creates a new Server instance
func NewServer(rootDir string, basicAuth *BasicAuth, pathACL *PathACL) *Server {
	return &Server{
		rootDir:      rootDir,
		basicAuth:    basicAuth,
		pathACL:      pathACL,
		listCache:    newListLRU(listCacheMaxEntries, listCacheMaxBytes),
		listInflight: make(map[string]*listFlight),
		fileCache:    make(map[string]smallFileEntry),
	}
}

// HandleListFiles returns file list as JSON
func (s *Server) HandleListFiles(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		path = "/"
	}

	cleanPath, err := archive.SanitizePath(s.rootDir, path)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanPath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	offset, limit, err := parseListWindow(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	payload, status, err := s.listPage(cleanPath, offset, limit)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	body, err := encodeListPayload(payload)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(body); err != nil {
		return
	}
}

// HandleSearch performs file search
func (s *Server) HandleSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if query == "" {
		http.Error(w, "Missing query parameter 'q'", http.StatusBadRequest)
		return
	}

	maxResults := 100
	if maxStr := r.URL.Query().Get("max"); maxStr != "" {
		if m, err := strconv.Atoi(maxStr); err == nil && m > 0 {
			maxResults = m
		}
	}

	results, err := search.Search(s.rootDir, query, maxResults)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Filter by ACL
	var filteredResults []search.Result
	for _, result := range results {
		if s.pathACL.IsAllowed(result.Path) {
			filteredResults = append(filteredResults, result)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"query":   query,
		"results": filteredResults,
		"count":   len(filteredResults),
	})
}

// inlineMIME is the set of extensions browsers can open directly.
// Keys are lowercase and include the leading dot.
var inlineMIME = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".jpe":  "image/jpeg",
	".jfif": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".ico":  "image/x-icon",
	".svg":  "image/svg+xml",
	".avif": "image/avif",
	".pdf":  "application/pdf",
	".txt":  "text/plain; charset=utf-8",
	".log":  "text/plain; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".xml":  "application/xml; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".mjs":  "text/javascript; charset=utf-8",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".m4a":  "audio/mp4",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".ogv":  "video/ogg",
}

// contentDisposition returns the MIME type and whether the browser should display the file.
func contentDisposition(name string) (contentType string, inline bool) {
	ext := strings.ToLower(filepath.Ext(name))
	if ct, ok := inlineMIME[ext]; ok {
		return ct, true
	}
	ct := mime.TypeByExtension(ext)
	if ct == "" {
		ct = "application/octet-stream"
	}
	return ct, false
}

// HandleDownload serves file download with Range support.
// Images, PDF, and other browser-renderable types are sent inline so the browser opens them.
func (s *Server) HandleDownload(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/download")
	if path == "" {
		path = "/"
	}

	cleanPath, err := archive.SanitizePath(s.rootDir, path)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanPath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(s.rootDir, cleanPath)
	file, err := os.Open(fullPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if info.IsDir() {
		http.Error(w, "Cannot download directory", http.StatusBadRequest)
		return
	}

	box, resize, err := parseResizeBox(r.URL.Query())
	if err == nil && resize && isRasterImage(info.Name()) && s.serveResizedImage(w, r, info, file, box) {
		return
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		http.Error(w, seekErr.Error(), http.StatusInternalServerError)
		return
	}

	// Previewable types are displayed by the browser. Everything else is downloaded.
	contentType, inline := contentDisposition(info.Name())
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, info.Name()))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if contentType == "text/html; charset=utf-8" || contentType == "image/svg+xml" {
		// Keep uploaded HTML and SVG from running scripts in this origin.
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Connection", "keep-alive") // Keep connection alive for large downloads
	etag := fileETag(info)
	w.Header().Set("ETag", etag)
	// Revalidate with ETag so a replaced file is not kept stale, while repeat
	// reads can finish with 304 and skip the body.
	w.Header().Set("Cache-Control", "public, max-age=300, must-revalidate")

	// Small files are served from memory after the first read. Range requests
	// still go through the open file so partial downloads stay correct.
	if r.Header.Get("Range") == "" && info.Size() <= smallFileMax {
		if data, ok := s.cachedSmallFile(fullPath, info, file); ok {
			http.ServeContent(w, r, info.Name(), info.ModTime(), bytes.NewReader(data))
			return
		}
	}

	// Support Range requests for resumable downloads
	// http.ServeContent handles Range requests automatically and efficiently
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// serveResizedImage writes a scaled JPEG, PNG, or GIF.
// It returns false when the request should fall back to the original file.
func (s *Server) serveResizedImage(w http.ResponseWriter, r *http.Request, info os.FileInfo, file *os.File, box resizeBox) bool {
	if info.Size() > maxImageSource {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxImageSource+1))
	if err != nil || int64(len(data)) != info.Size() {
		return false
	}

	cacheKey := fmt.Sprintf("%s\x00%d\x00%d", file.Name(), box.width, box.height)
	resized, contentType, err := s.cachedResizedImage(cacheKey, info, func() ([]byte, string, error) {
		return resizeImageBytes(info.Name(), data, box)
	})
	if err != nil {
		contentType, _ = contentDisposition(info.Name())
		writeInlineFile(w, r, info, data, contentType, fileETag(info))
		return true
	}

	writeInlineFile(w, r, info, resized, contentType, fmt.Sprintf(`"%x-%x-%d-%d"`, info.Size(), info.ModTime().UnixNano(), box.width, box.height))
	return true
}

func writeInlineFile(w http.ResponseWriter, r *http.Request, info os.FileInfo, data []byte, contentType, etag string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", info.Name()))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "public, max-age=300, must-revalidate")
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, info.Name(), info.ModTime(), bytes.NewReader(data))
}

// HandleZip creates and serves a zip archive of a directory
func (s *Server) HandleZip(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/zip")
	if path == "" {
		path = "/"
	}

	cleanPath, err := archive.SanitizePath(s.rootDir, path)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanPath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(s.rootDir, cleanPath)
	info, err := os.Stat(fullPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	if !info.IsDir() {
		http.Error(w, "Not a directory", http.StatusBadRequest)
		return
	}

	// Set headers for zip download
	zipName := filepath.Base(cleanPath)
	if zipName == "." || zipName == "" {
		zipName = "archive"
	}
	zipName += ".zip"

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", zipName))

	// Create zip and stream to response
	if err := archive.CreateZip(s.rootDir, cleanPath, w); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

// HandleUpload handles file upload
func (s *Server) HandleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		s.handlePostUpload(w, r)
	} else if r.Method == "PUT" {
		s.handlePutUpload(w, r)
	} else {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePostUpload(w http.ResponseWriter, r *http.Request) {
	// Check Content-Type
	contentType := r.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "multipart/form-data") {
		http.Error(w, fmt.Sprintf("Invalid Content-Type: %s. Expected multipart/form-data", contentType), http.StatusBadRequest)
		return
	}

	// Parse multipart form (10GB max for large file uploads)
	// Use a large value to support big files, but still have some limit to prevent abuse
	if err := r.ParseMultipartForm(10 << 30); err != nil {
		http.Error(w, fmt.Sprintf("Failed to parse multipart form: %v", err), http.StatusBadRequest)
		return
	}

	uploadPath := r.FormValue("path")
	if uploadPath == "" {
		uploadPath = "/"
	}

	cleanPath, err := archive.SanitizePath(s.rootDir, uploadPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Invalid path '%s': %v", uploadPath, err), http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanPath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	targetDir := filepath.Join(s.rootDir, cleanPath)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		http.Error(w, fmt.Sprintf("Failed to create target directory: %v", err), http.StatusInternalServerError)
		return
	}

	var uploadedFiles []string
	var uploadErrors []string
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		// Try single file
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, fmt.Sprintf("No files found in request. Error: %v", err), http.StatusBadRequest)
			return
		}
		defer file.Close()
		filename := filepath.Base(header.Filename)
		targetPath := filepath.Join(targetDir, filename)

		dst, err := os.Create(targetPath)
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to create file '%s': %v", filename, err), http.StatusInternalServerError)
			return
		}

		if _, err := io.Copy(dst, file); err != nil {
			dst.Close()
			http.Error(w, fmt.Sprintf("Failed to write file '%s': %v", filename, err), http.StatusInternalServerError)
			return
		}
		dst.Close()
		uploadedFiles = append(uploadedFiles, filename)
	} else {
		for _, fileHeader := range files {
			file, err := fileHeader.Open()
			if err != nil {
				uploadErrors = append(uploadErrors, fmt.Sprintf("Failed to open file '%s': %v", fileHeader.Filename, err))
				continue
			}

			filename := filepath.Base(fileHeader.Filename)
			targetPath := filepath.Join(targetDir, filename)

			dst, err := os.Create(targetPath)
			if err != nil {
				file.Close()
				uploadErrors = append(uploadErrors, fmt.Sprintf("Failed to create file '%s': %v", filename, err))
				continue
			}

			if _, err := io.Copy(dst, file); err != nil {
				file.Close()
				dst.Close()
				uploadErrors = append(uploadErrors, fmt.Sprintf("Failed to write file '%s': %v", filename, err))
				continue
			}

			file.Close()
			dst.Close()
			uploadedFiles = append(uploadedFiles, filename)
		}

		// If no files were uploaded successfully, return error
		if len(uploadedFiles) == 0 {
			errorMsg := "No files were uploaded successfully"
			if len(uploadErrors) > 0 {
				errorMsg += ". Errors: " + strings.Join(uploadErrors, "; ")
			}
			http.Error(w, errorMsg, http.StatusBadRequest)
			return
		}
	}

	s.invalidateListCache(cleanPath)

	w.Header().Set("Content-Type", "application/json")
	response := map[string]interface{}{
		"success": true,
		"files":   uploadedFiles,
		"count":   len(uploadedFiles),
	}
	if len(uploadErrors) > 0 {
		response["errors"] = uploadErrors
		response["warning"] = fmt.Sprintf("%d file(s) uploaded successfully, but %d error(s) occurred", len(uploadedFiles), len(uploadErrors))
	}
	json.NewEncoder(w).Encode(response)
}

func (s *Server) handlePutUpload(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/upload")
	if path == "" {
		http.Error(w, "Missing file path", http.StatusBadRequest)
		return
	}

	cleanPath, err := archive.SanitizePath(s.rootDir, path)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanPath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(s.rootDir, cleanPath)

	// Create parent directory if needed
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	file, err := os.Create(fullPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer file.Close()

	if _, err := io.Copy(file, r.Body); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.invalidateListCache(cleanPath)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"path":    cleanPath,
	})
}

// HandleMkdir creates a single directory in the current path.
// Request body: {"path":"/parent","name":"folder"}
func (s *Server) HandleMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if !validFolderName(name) {
		http.Error(w, "Invalid folder name", http.StatusBadRequest)
		return
	}

	parent := req.Path
	if parent == "" {
		parent = "/"
	}

	cleanParent, err := archive.SanitizePath(s.rootDir, parent)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	targetRel := filepath.Join(cleanParent, name)
	cleanTarget, err := archive.SanitizePath(s.rootDir, targetRel)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanParent) || !s.pathACL.IsAllowed("/"+filepath.ToSlash(cleanTarget)) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	parentFull := filepath.Join(s.rootDir, cleanParent)
	info, err := os.Stat(parentFull)
	if err != nil {
		http.Error(w, "Parent directory not found", http.StatusNotFound)
		return
	}
	if !info.IsDir() {
		http.Error(w, "Parent path is not a directory", http.StatusBadRequest)
		return
	}

	fullPath := filepath.Join(s.rootDir, cleanTarget)
	if _, err := os.Stat(fullPath); err == nil {
		http.Error(w, "Folder already exists", http.StatusConflict)
		return
	} else if !os.IsNotExist(err) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := os.Mkdir(fullPath, 0755); err != nil {
		http.Error(w, fmt.Sprintf("Failed to create folder: %v", err), http.StatusInternalServerError)
		return
	}

	s.invalidateListCache(cleanParent)

	respPath := "/" + filepath.ToSlash(cleanTarget)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"path":    respPath,
		"name":    name,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleRename renames a directory inside its current parent.
// Request body: {"path":"/parent/old","name":"new"}
func (s *Server) HandleRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if !validFolderName(name) {
		http.Error(w, "Invalid folder name", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Path) == "" || req.Path == "/" {
		http.Error(w, "Cannot rename root", http.StatusBadRequest)
		return
	}

	cleanSrc, err := archive.SanitizePath(s.rootDir, req.Path)
	if err != nil || cleanSrc == "" || cleanSrc == "." {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	parent := filepath.Dir(cleanSrc)
	if parent == "." {
		parent = ""
	}
	cleanDst, err := archive.SanitizePath(s.rootDir, filepath.Join(parent, name))
	if err != nil || cleanDst == "" || cleanDst == "." {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed("/"+filepath.ToSlash(cleanSrc)) || !s.pathACL.IsAllowed("/"+filepath.ToSlash(cleanDst)) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	srcFull := filepath.Join(s.rootDir, cleanSrc)
	info, err := os.Stat(srcFull)
	if err != nil {
		if os.IsNotExist(err) {
			http.Error(w, "Folder not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !info.IsDir() {
		http.Error(w, "Not a directory", http.StatusBadRequest)
		return
	}

	dstFull := filepath.Join(s.rootDir, cleanDst)
	if cleanDst != cleanSrc {
		if _, err := os.Stat(dstFull); err == nil {
			http.Error(w, "Folder already exists", http.StatusConflict)
			return
		} else if !os.IsNotExist(err) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.Rename(srcFull, dstFull); err != nil {
			http.Error(w, fmt.Sprintf("Failed to rename folder: %v", err), http.StatusInternalServerError)
			return
		}
	}

	s.invalidateListCache(cleanSrc)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"path":    "/" + filepath.ToSlash(cleanDst),
		"name":    name,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// validFolderName reports whether name is a single path segment safe to create.
func validFolderName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return false
	}
	return name == filepath.Base(name)
}

// HandleDelete handles file/directory deletion
func (s *Server) HandleDelete(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/delete")
	if path == "" {
		http.Error(w, "Missing path", http.StatusBadRequest)
		return
	}

	cleanPath, err := archive.SanitizePath(s.rootDir, path)
	if err != nil {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	if !s.pathACL.IsAllowed(cleanPath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(s.rootDir, cleanPath)
	info, err := os.Stat(fullPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	if info.IsDir() {
		if err := os.RemoveAll(fullPath); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		if err := os.Remove(fullPath); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	s.invalidateListCache(cleanPath)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"path":    cleanPath,
	})
}
