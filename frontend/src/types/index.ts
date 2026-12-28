// Type definitions for the application

export interface FileInfo {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mod_time: string;
}

export interface ListResponse {
  path: string;
  total: number;
  offset: number;
  limit: number;
  files: FileInfo[];
}

export interface SearchResult {
  path: string;
  is_dir: boolean;
  size: number;
  mod_time: string;
}

export interface SearchResponse {
  query: string;
  results: SearchResult[];
  count: number;
}

export interface UploadResponse {
  success: boolean;
  files: string[];
  count: number;
}

export interface DeleteResponse {
  success: boolean;
  path: string;
}

export interface MkdirResponse {
  success: boolean;
  path: string;
  name: string;
}

export interface RenameResponse {
  success: boolean;
  path: string;
  name: string;
}
