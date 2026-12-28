// API service for communicating with backend

import type {
  ListResponse,
  SearchResponse,
  UploadResponse,
  DeleteResponse,
  MkdirResponse,
  RenameResponse,
} from '../types';

const API_BASE = '/api';

// Helper function to handle fetch errors
async function handleResponse<T>(response: Response): Promise<T> {
  if (!response.ok) {
    if (response.status === 401) {
      throw new Error('需要认证，请使用支持 Basic Auth 的客户端');
    }
    if (response.status === 403) {
      throw new Error('访问被拒绝');
    }
    const errorText = await response.text().catch(() => response.statusText);
    throw new Error(`HTTP ${response.status}: ${errorText}`);
  }
  return response.json();
}

export const LIST_PAGE_SIZE = 200;

const listInflight = new Map<string, Promise<ListResponse>>();

// List one page of a directory. Concurrent requests for the same page share one fetch.
export async function listFiles(
  path: string = '/',
  offset: number = 0,
  limit: number = LIST_PAGE_SIZE,
): Promise<ListResponse> {
  const key = `${path}\n${offset}\n${limit}`;
  const pending = listInflight.get(key);
  if (pending) return pending;

  const params = new URLSearchParams({
    path,
    offset: String(offset),
    limit: String(limit),
  });
  const url = `${API_BASE}/list?${params.toString()}`;
  const request = fetch(url)
    .then((response) => handleResponse<ListResponse>(response))
    .finally(() => {
      listInflight.delete(key);
    });
  listInflight.set(key, request);
  return request;
}

// Search files
export async function searchFiles(
  query: string,
  maxResults: number = 100
): Promise<SearchResponse> {
  const url = `${API_BASE}/search?q=${encodeURIComponent(query)}&max=${maxResults}`;
  const response = await fetch(url);
  return handleResponse<SearchResponse>(response);
}

// Upload files with progress callback
export function uploadFilesWithProgress(
  files: File[],
  path: string = '/',
  onProgress?: (fileIndex: number, progress: number, loaded: number, total: number) => void
): Promise<UploadResponse[]> {
  return Promise.all(
    files.map((file, index) => {
      return new Promise<UploadResponse>((resolve, reject) => {
        const formData = new FormData();
        formData.append('path', path);
        formData.append('files', file);

        const xhr = new XMLHttpRequest();

        // Track upload progress
        xhr.upload.addEventListener('progress', (e) => {
          if (e.lengthComputable && onProgress) {
            const progress = Math.round((e.loaded / e.total) * 100);
            onProgress(index, progress, e.loaded, e.total);
          }
        });

        xhr.addEventListener('load', () => {
          if (xhr.status >= 200 && xhr.status < 300) {
            try {
              const response = JSON.parse(xhr.responseText) as UploadResponse;
              resolve(response);
            } catch (error) {
              reject(new Error('Failed to parse response'));
            }
          } else {
            if (xhr.status === 401) {
              reject(new Error('需要认证，请使用支持 Basic Auth 的客户端'));
            } else if (xhr.status === 403) {
              reject(new Error('访问被拒绝'));
            } else if (xhr.status === 408 || xhr.status === 504) {
              reject(new Error('Server Timeout'));
            } else {
              reject(new Error(`HTTP ${xhr.status}: ${xhr.statusText}`));
            }
          }
        });

        xhr.addEventListener('error', () => {
          // Check if it's a timeout by examining readyState
          if (xhr.readyState === XMLHttpRequest.DONE && xhr.status === 0) {
            reject(new Error('Server Timeout'));
          } else {
            reject(new Error('Network error'));
          }
        });

        xhr.addEventListener('abort', () => {
          reject(new Error('Upload aborted'));
        });

        xhr.addEventListener('timeout', () => {
          reject(new Error('Server Timeout'));
        });

        xhr.open('POST', `${API_BASE}/upload`);
        // Set timeout to 30 minutes (1800000ms) for large file uploads
        xhr.timeout = 30 * 60 * 1000;
        xhr.send(formData);
      });
    })
  );
}

// Upload files (backward compatible, without progress)
export async function uploadFiles(
  files: File[],
  path: string = '/'
): Promise<UploadResponse> {
  const formData = new FormData();
  formData.append('path', path);
  for (const file of files) {
    formData.append('files', file);
  }

  const response = await fetch(`${API_BASE}/upload`, {
    method: 'POST',
    body: formData,
  });

  return handleResponse<UploadResponse>(response);
}

// Create a folder in the given directory
export async function createFolder(path: string, name: string): Promise<MkdirResponse> {
  const response = await fetch(`${API_BASE}/mkdir`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, name }),
  });
  return handleResponse<MkdirResponse>(response);
}

// Rename a folder in place. path is the current folder path.
export async function renameFolder(path: string, name: string): Promise<RenameResponse> {
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  const response = await fetch(`${API_BASE}/rename`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path: normalizedPath, name }),
  });
  return handleResponse<RenameResponse>(response);
}

// Delete file or directory
export async function deleteFile(path: string): Promise<DeleteResponse> {
  // Ensure path starts with /
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  const url = `${API_BASE}/delete${normalizedPath}`;
  const response = await fetch(url, {
    method: 'DELETE',
  });
  return handleResponse<DeleteResponse>(response);
}

// Get download URL
export function getDownloadUrl(path: string): string {
  // Ensure path starts with /
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  return `${API_BASE}/download${normalizedPath}`;
}

// Get zip download URL
export function getZipUrl(path: string): string {
  // Ensure path starts with /
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  return `${API_BASE}/zip${normalizedPath}`;
}
