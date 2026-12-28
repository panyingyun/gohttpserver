import React, { useState, useEffect, useCallback, useRef } from 'react';
import { createFolder, LIST_PAGE_SIZE, listFiles, uploadFilesWithProgress } from './services/api';
import { Header } from './components/Header';
import { FileList } from './components/FileList';
import { TransferCenter } from './components/TransferCenter';
import { formatSize } from './utils/format';
import type { FileInfo, SearchResult } from './types';

const STORAGE_KEY_PATH = 'ghs-current-path';

function normalizePath(p: string): string {
  const path = p.trim() || '/';
  return path.startsWith('/') ? path : `/${path}`;
}

function getInitialPath(): string {
  if (typeof window === 'undefined') return '/';
  try {
    const urlParams = new URLSearchParams(window.location.search);
    const pathParam = urlParams.get('path');
    if (pathParam != null && pathParam !== '') return normalizePath(pathParam);
    const saved = localStorage.getItem(STORAGE_KEY_PATH);
    if (saved != null && saved !== '') return normalizePath(saved);
  } catch {
    // ignore
  }
  return '/';
}

function savePathToStorage(path: string) {
  try {
    localStorage.setItem(STORAGE_KEY_PATH, path);
  } catch {
    // ignore localStorage errors
  }
}

function updatePathInUrl(path: string) {
  const url = new URL(window.location.href);
  if (path === '/' || path === '') {
    url.searchParams.delete('path');
  } else {
    url.searchParams.set('path', path);
  }
  window.history.replaceState({ path }, '', url.toString());
}

interface Transfer {
  id: string;
  name: string;
  type: 'download' | 'upload';
  status: 'active' | 'paused' | 'completed' | 'error';
  progress: number;
  speed?: string;
  size?: string;
  timeLeft?: string;
}

const App: React.FC = () => {
  const [currentPath, setCurrentPath] = useState(getInitialPath);
  const [files, setFiles] = useState<FileInfo[]>([]);
  const [total, setTotal] = useState(0);
  const [paging, setPaging] = useState(true);
  const [isLoading, setIsLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [transfers, setTransfers] = useState<Transfer[]>([]);
  const pageRef = useRef({ path: '/', offset: 0, total: 0, paging: true, loading: false, gen: 0 });

  const loadFiles = useCallback(async (path: string = currentPath) => {
    const normalizedPath = normalizePath(path);
    const gen = pageRef.current.gen + 1;
    pageRef.current = { path: normalizedPath, offset: 0, total: 0, paging: true, loading: true, gen };
    setIsLoading(true);
    setLoadingMore(false);
    setPaging(true);
    setError(null);

    try {
      const response = await listFiles(normalizedPath, 0, LIST_PAGE_SIZE);
      if (gen !== pageRef.current.gen) return;
      const pageFiles = Array.isArray(response.files) ? response.files : [];
      const pageTotal = typeof response.total === 'number' ? response.total : pageFiles.length;
      pageRef.current.offset = pageFiles.length;
      pageRef.current.total = pageTotal;
      pageRef.current.loading = false;
      setFiles(pageFiles);
      setTotal(pageTotal);
      const resolvedPath = response.path || normalizedPath;
      setCurrentPath(resolvedPath);
      savePathToStorage(resolvedPath);
      updatePathInUrl(resolvedPath);
    } catch (err) {
      if (gen !== pageRef.current.gen) return;
      const errorMessage = err instanceof Error ? err.message : '加载失败';
      setError(errorMessage);
      setFiles([]);
      setTotal(0);
      pageRef.current.loading = false;
    } finally {
      if (gen === pageRef.current.gen) {
        setIsLoading(false);
      }
    }
  }, [currentPath]);

  const loadMore = useCallback(async () => {
    const state = pageRef.current;
    if (!state.paging || state.loading || state.offset >= state.total) return;
    state.loading = true;
    setLoadingMore(true);
    const gen = state.gen;
    try {
      const response = await listFiles(state.path, state.offset, LIST_PAGE_SIZE);
      if (gen !== pageRef.current.gen) return;
      const pageFiles = Array.isArray(response.files) ? response.files : [];
      const pageTotal = typeof response.total === 'number' ? response.total : state.total;
      pageRef.current.offset = pageFiles.length === 0 ? pageTotal : state.offset + pageFiles.length;
      pageRef.current.total = pageTotal;
      setFiles((prev) => [...prev, ...pageFiles]);
      setTotal(pageTotal);
    } catch (err) {
      if (gen !== pageRef.current.gen) return;
      const errorMessage = err instanceof Error ? err.message : '加载失败';
      setError(errorMessage);
    } finally {
      if (gen === pageRef.current.gen) {
        pageRef.current.loading = false;
        setLoadingMore(false);
      }
    }
  }, []);

  useEffect(() => {
    const initialPath = getInitialPath();
    updatePathInUrl(initialPath);
    loadFiles(initialPath);
  }, []);

  const handleNavigate = useCallback((path: string) => {
    loadFiles(path);
  }, [loadFiles]);

  const handleSearchResults = useCallback((results: SearchResult[]) => {
    // Convert search results to FileInfo format
    const fileInfos: FileInfo[] = results.map((r) => ({
      name: r.path.split('/').pop() || r.path,
      path: r.path,
      is_dir: r.is_dir,
      size: r.size,
      mod_time: r.mod_time,
    }));
    pageRef.current.paging = false;
    pageRef.current.loading = false;
    setPaging(false);
    setLoadingMore(false);
    setFiles(fileInfos);
    setTotal(fileInfos.length);
  }, []);

  const handleSearchClear = useCallback(() => {
    loadFiles();
  }, [loadFiles]);

  const handleError = useCallback((errorMessage: string) => {
    setError(errorMessage);
    setTimeout(() => setError(null), 5000);
  }, []);

  // Track upload progress for each file
  const uploadProgressRef = useRef<Map<string, { loaded: number; total: number; lastTime: number; lastLoaded: number }>>(new Map());

  const handleUploadProgress = useCallback((fileId: string, _file: File, progress: number, loaded: number, total: number) => {
    const now = Date.now();
    const progressData = uploadProgressRef.current.get(fileId);
    
    let speed = '0 MB/s';
    let timeLeft: string | undefined;

    if (progressData) {
      const timeDiff = (now - progressData.lastTime) / 1000; // seconds
      const loadedDiff = loaded - progressData.lastLoaded;
      
      if (timeDiff > 0) {
        const bytesPerSecond = loadedDiff / timeDiff;
        const mbPerSecond = bytesPerSecond / (1024 * 1024);
        speed = `${mbPerSecond.toFixed(2)} MB/s`;
        
        if (bytesPerSecond > 0) {
          const remaining = total - loaded;
          const secondsLeft = remaining / bytesPerSecond;
          if (secondsLeft < 60) {
            timeLeft = `${Math.round(secondsLeft)}s`;
          } else if (secondsLeft < 3600) {
            timeLeft = `${Math.round(secondsLeft / 60)}m`;
          } else {
            timeLeft = `${Math.round(secondsLeft / 3600)}h`;
          }
        }
      }
    }

    uploadProgressRef.current.set(fileId, {
      loaded,
      total,
      lastTime: now,
      lastLoaded: loaded,
    });

    setTransfers((prev) =>
      prev.map((t) =>
        t.id === fileId
          ? {
              ...t,
              progress,
              speed,
              timeLeft,
              size: formatSize(total),
            }
          : t
      )
    );
  }, []);

  const handleUploadFiles = useCallback(async (files: File[]) => {
    if (files.length === 0) return;

    // Create transfer tasks for each file
    const newTransfers: Transfer[] = files.map((file, index) => {
      const fileId = `upload-${Date.now()}-${index}`;
      return {
        id: fileId,
        name: file.name,
        type: 'upload',
        status: 'active',
        progress: 0,
        size: formatSize(file.size),
      };
    });

    setTransfers((prev) => [...prev, ...newTransfers]);

    // Upload files individually to handle errors per file
    const uploadPromises = files.map(async (file, index) => {
      const fileId = newTransfers[index].id;
      try {
        await uploadFilesWithProgress(
          [file],
          currentPath,
          (fileIndex, progress, loaded, total) => {
            if (fileIndex === 0) {
              handleUploadProgress(fileId, file, progress, loaded, total);
            }
          }
        );

        // Mark as completed
        setTransfers((prev) =>
          prev.map((t) =>
            t.id === fileId
              ? { ...t, status: 'completed' as const, progress: 100 }
              : t
          )
        );

        // Clean up progress tracking
        uploadProgressRef.current.delete(fileId);
      } catch (error) {
        const errorMessage = error instanceof Error ? error.message : '上传失败';
        
        // Mark as error with specific error message
        setTransfers((prev) =>
          prev.map((t) =>
            t.id === fileId
              ? { ...t, status: 'error' as const }
              : t
          )
        );

        // Clean up progress tracking
        uploadProgressRef.current.delete(fileId);

        // Only show error notification for timeout errors
        if (errorMessage.includes('Timeout') || errorMessage.includes('timeout')) {
          handleError(`文件 "${file.name}" 上传超时，请重试`);
        }
      }
    });

    try {
      await Promise.all(uploadPromises);
      // Refresh file list after uploads complete
      // Use setTimeout to ensure state updates are processed first
      setTimeout(() => {
        loadFiles();
      }, 500);
    } catch (error) {
      // Individual errors are already handled above
      // Still refresh in case some files succeeded
      setTimeout(() => {
        loadFiles();
      }, 500);
    }
  }, [currentPath, loadFiles, handleUploadProgress, handleError]);


  const handlePause = (id: string) => {
    setTransfers((prev) =>
      prev.map((t) =>
        t.id === id ? { ...t, status: 'paused' as const } : t
      )
    );
  };

  const handleResume = (id: string) => {
    setTransfers((prev) =>
      prev.map((t) =>
        t.id === id ? { ...t, status: 'active' as const } : t
      )
    );
  };

  const handleClearTransfers = () => {
    setTransfers((prev) => prev.filter((t) => t.status !== 'completed'));
  };

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const folderInputRef = useRef<HTMLInputElement | null>(null);
  const [showUploadMenu, setShowUploadMenu] = useState(false);
  const [showCreateFolder, setShowCreateFolder] = useState(false);
  const [folderName, setFolderName] = useState('');
  const [folderError, setFolderError] = useState<string | null>(null);
  const [creatingFolder, setCreatingFolder] = useState(false);
  const menuContainerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (menuContainerRef.current && !menuContainerRef.current.contains(e.target as Node)) {
        setShowUploadMenu(false);
      }
    };
    if (showUploadMenu) {
      document.addEventListener('click', handleClickOutside);
      return () => document.removeEventListener('click', handleClickOutside);
    }
  }, [showUploadMenu]);

  const handleUploadFolder = useCallback(async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    const files = Array.from(fileList);
    const basePath = currentPath.replace(/\/$/, '') || '';

    const newTransfers: Transfer[] = files.map((file, index) => {
      const fileId = `upload-${Date.now()}-${index}`;
      return {
        id: fileId,
        name: (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name,
        type: 'upload',
        status: 'active',
        progress: 0,
        size: formatSize(file.size),
      };
    });
    setTransfers((prev) => [...prev, ...newTransfers]);

    const uploadPromises = files.map(async (file, index) => {
      const fileId = newTransfers[index].id;
      const relativePath = (file as File & { webkitRelativePath?: string }).webkitRelativePath || '';
      const relativeDir = relativePath.includes('/') ? relativePath.replace(/\/[^/]+$/, '') : '';
      const targetPath = relativeDir ? `${basePath}/${relativeDir}` : basePath || '/';

      try {
        await uploadFilesWithProgress(
          [file],
          targetPath,
          (fileIndex, progress, loaded, total) => {
            if (fileIndex === 0) handleUploadProgress(fileId, file, progress, loaded, total);
          }
        );
        setTransfers((prev) =>
          prev.map((t) => (t.id === fileId ? { ...t, status: 'completed' as const, progress: 100 } : t))
        );
        uploadProgressRef.current.delete(fileId);
      } catch (error) {
        const errorMessage = error instanceof Error ? error.message : '上传失败';
        setTransfers((prev) =>
          prev.map((t) => (t.id === fileId ? { ...t, status: 'error' as const } : t))
        );
        uploadProgressRef.current.delete(fileId);
        if (String(errorMessage).includes('Timeout') || String(errorMessage).includes('timeout')) {
          handleError(`文件 "${file.name}" 上传超时，请重试`);
        }
      }
    });

    try {
      await Promise.all(uploadPromises);
      setTimeout(() => loadFiles(), 500);
    } catch {
      setTimeout(() => loadFiles(), 500);
    }
  }, [currentPath, loadFiles, handleUploadProgress, handleError]);

  useEffect(() => {
    if (showCreateFolder) {
      folderInputRef.current?.focus();
    }
  }, [showCreateFolder]);

  const openCreateFolder = () => {
    setShowUploadMenu(false);
    setFolderName('');
    setFolderError(null);
    setShowCreateFolder(true);
  };

  const closeCreateFolder = () => {
    if (creatingFolder) return;
    setShowCreateFolder(false);
    setFolderName('');
    setFolderError(null);
  };

  const submitCreateFolder = async () => {
    const name = folderName.trim();
    if (!name) {
      setFolderError('请输入文件夹名称');
      return;
    }
    if (name === '.' || name === '..' || name.includes('/') || name.includes('\\')) {
      setFolderError('文件夹名称不能包含 / 或 \\');
      return;
    }

    setCreatingFolder(true);
    setFolderError(null);
    try {
      await createFolder(currentPath, name);
      setShowCreateFolder(false);
      setFolderName('');
      await loadFiles();
    } catch (err) {
      const message = err instanceof Error ? err.message : '创建失败';
      if (message.includes('409') || /exist/i.test(message)) {
        setFolderError('文件夹已存在');
      } else if (message.includes('400') || /invalid/i.test(message)) {
        setFolderError('文件夹名称无效');
      } else {
        setFolderError(message);
      }
    } finally {
      setCreatingFolder(false);
    }
  };

  const openFilePicker = () => {
    setShowUploadMenu(false);
    fileInputRef.current?.click();
  };
  const openFolderPicker = () => {
    setShowUploadMenu(false);
    const input = document.createElement('input');
    input.type = 'file';
    input.style.display = 'none';
    input.setAttribute('webkitdirectory', '');
    input.setAttribute('directory', '');
    input.setAttribute('multiple', '');
    input.onchange = async (e: Event) => {
      const list = (e.target as HTMLInputElement).files;
      if (list && list.length > 0) {
        await handleUploadFolder(list);
      }
      input.remove();
    };
    input.oncancel = () => input.remove();
    document.body.appendChild(input);
    input.click();
  };

  return (
    <div className="flex h-screen overflow-hidden bg-background-light dark:bg-background-dark font-display text-[#111318] dark:text-white">
      <main className="flex-1 flex flex-col h-full bg-background-light dark:bg-background-dark relative overflow-hidden">
        <Header
          path={currentPath}
          onNavigate={handleNavigate}
          onSearchResults={handleSearchResults}
          onClearSearch={handleSearchClear}
        />

        <div className="flex-1 min-h-0 overflow-hidden p-8 flex flex-col">
          <div className="flex items-center justify-between mb-6">
            <h2 className="text-xl font-bold text-[#111318] dark:text-white">
              Files & Folders
              {!isLoading && total > 0 && (
                <span className="ml-3 text-sm font-medium text-[#616f89] dark:text-text-muted">
                  {paging ? `${files.length} / ${total}` : total}
                </span>
              )}
            </h2>
            <div className="flex gap-2">
              <button className="flex items-center gap-2 px-3 py-1.5 bg-white dark:bg-[#1a2130] border border-[#f0f2f4] dark:border-[#2d3748] rounded-lg text-sm font-medium text-[#616f89] dark:text-text-muted hover:text-primary dark:hover:text-white transition-colors">
                <span className="material-symbols-outlined text-sm">filter_list</span>
                Filter
              </button>
              <button className="flex items-center gap-2 px-3 py-1.5 bg-white dark:bg-[#1a2130] border border-[#f0f2f4] dark:border-[#2d3748] rounded-lg text-sm font-medium text-[#616f89] dark:text-text-muted hover:text-primary dark:hover:text-white transition-colors">
                <span className="material-symbols-outlined text-sm">list</span>
                List
              </button>
            </div>
          </div>

          {error && (
            <div className="mb-4 bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/20 text-red-700 dark:text-red-400 px-4 py-3 rounded-lg text-sm">
              {error}
            </div>
          )}

          {isLoading ? (
            <div className="bg-white dark:bg-[#1a2130] rounded-xl border border-[#f0f2f4] dark:border-[#2d3748] p-8 text-center">
              <span className="material-symbols-outlined text-4xl text-[#616f89] mb-2 animate-spin">
                refresh
              </span>
              <p className="text-[#616f89] dark:text-text-muted">加载中...</p>
            </div>
          ) : (
            <div className="flex-1 min-h-0">
              <FileList
                files={files}
                resetKey={paging ? currentPath : 'search'}
                hasMore={paging && files.length < total}
                loadingMore={loadingMore}
                onLoadMore={loadMore}
                onNavigate={handleNavigate}
                onRefresh={() => loadFiles()}
                onError={handleError}
              />
            </div>
          )}
        </div>

        <div ref={menuContainerRef} className="absolute bottom-8 right-8 z-10 flex flex-col items-end gap-2">
          {showUploadMenu && (
            <div className="flex flex-col rounded-xl border border-[#f0f2f4] dark:border-[#2d3748] bg-white dark:bg-[#1a2130] shadow-2xl overflow-hidden min-w-[160px]">
              <button
                type="button"
                className="flex items-center gap-3 px-4 py-3 text-left text-sm font-medium text-[#111318] dark:text-white hover:bg-gray-50 dark:hover:bg-white/10 transition-colors"
                onClick={openFilePicker}
              >
                <span className="material-symbols-outlined text-xl text-primary">upload_file</span>
                上传文件
              </button>
              <button
                type="button"
                className="flex items-center gap-3 px-4 py-3 text-left text-sm font-medium text-[#111318] dark:text-white hover:bg-gray-50 dark:hover:bg-white/10 transition-colors border-t border-[#f0f2f4] dark:border-[#2d3748]"
                onClick={openFolderPicker}
              >
                <span className="material-symbols-outlined text-xl text-primary">folder</span>
                上传文件夹
              </button>
              <button
                type="button"
                className="flex items-center gap-3 px-4 py-3 text-left text-sm font-medium text-[#111318] dark:text-white hover:bg-gray-50 dark:hover:bg-white/10 transition-colors border-t border-[#f0f2f4] dark:border-[#2d3748]"
                onClick={openCreateFolder}
              >
                <span className="material-symbols-outlined text-xl text-primary">create_new_folder</span>
                创建文件夹
              </button>
            </div>
          )}
          <button
            type="button"
            className="size-14 bg-primary text-white rounded-full shadow-2xl flex items-center justify-center hover:scale-110 active:scale-95 transition-all shadow-primary/30"
            onClick={() => setShowUploadMenu((v) => !v)}
            title={showUploadMenu ? '关闭' : '新建'}
          >
            <span className="material-symbols-outlined text-3xl font-bold">add</span>
          </button>
        </div>
        <input
          ref={fileInputRef}
          type="file"
          multiple
          className="hidden"
          onChange={async (e) => {
            const list = e.target.files;
            if (list && list.length > 0) {
              await handleUploadFiles(Array.from(list));
            }
            e.target.value = '';
          }}
        />
      </main>

      {showCreateFolder && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 px-4"
          onClick={closeCreateFolder}
        >
          <div
            className="w-full max-w-sm rounded-xl border border-[#f0f2f4] dark:border-[#2d3748] bg-white dark:bg-[#1a2130] p-5 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-labelledby="create-folder-title"
          >
            <h3 id="create-folder-title" className="text-base font-semibold text-[#111318] dark:text-white">
              创建文件夹
            </h3>
            <input
              ref={folderInputRef}
              type="text"
              value={folderName}
              placeholder="请输入文件夹名称"
              className="mt-4 w-full rounded-lg border border-[#f0f2f4] dark:border-[#2d3748] bg-background-light dark:bg-[#101622] px-3 py-2 text-sm text-[#111318] dark:text-white outline-none focus:border-primary"
              onChange={(e) => {
                setFolderName(e.target.value);
                if (folderError) setFolderError(null);
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  void submitCreateFolder();
                } else if (e.key === 'Escape') {
                  e.preventDefault();
                  closeCreateFolder();
                }
              }}
              disabled={creatingFolder}
            />
            {folderError && (
              <p className="mt-2 text-sm text-red-600 dark:text-red-400">{folderError}</p>
            )}
            <div className="mt-5 flex justify-end gap-2">
              <button
                type="button"
                className="px-4 py-2 rounded-lg text-sm font-medium text-[#616f89] dark:text-text-muted hover:bg-gray-100 dark:hover:bg-white/10 transition-colors"
                onClick={closeCreateFolder}
                disabled={creatingFolder}
              >
                取消
              </button>
              <button
                type="button"
                className="px-4 py-2 rounded-lg text-sm font-medium bg-primary text-white hover:bg-primary/90 disabled:opacity-50 transition-colors"
                onClick={() => void submitCreateFolder()}
                disabled={creatingFolder || folderName.trim() === ''}
              >
                {creatingFolder ? '创建中...' : '确定'}
              </button>
            </div>
          </div>
        </div>
      )}

      <TransferCenter
        transfers={transfers}
        onPause={handlePause}
        onResume={handleResume}
        onClear={handleClearTransfers}
      />
    </div>
  );
};

export default App;
