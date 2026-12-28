import React, { useEffect, useRef, useState } from 'react';
import { formatDate, formatSize, isInlinePreview } from '../utils/format';
import { getDownloadUrl, getZipUrl, deleteFile, renameFolder } from '../services/api';
import { getBaseUrl } from '../utils/config';
import type { FileInfo } from '../types';

interface FileListProps {
  files: FileInfo[];
  resetKey: string;
  hasMore: boolean;
  loadingMore: boolean;
  onLoadMore: () => void;
  onNavigate: (path: string) => void;
  onRefresh: () => void;
  onError: (error: string) => void;
}

const getFileIcon = (fileName: string, isDir: boolean): string => {
  if (isDir) return 'folder';
  
  const ext = fileName.split('.').pop()?.toLowerCase();
  switch (ext) {
    case 'pdf':
      return 'picture_as_pdf';
    case 'png':
    case 'jpg':
    case 'jpeg':
    case 'gif':
    case 'svg':
      return 'image';
    case 'zip':
    case 'rar':
    case '7z':
      return 'archive';
    case 'mp4':
    case 'avi':
    case 'mov':
    case 'mkv':
      return 'movie';
    default:
      return 'description';
  }
};

const getFileIconColor = (fileName: string, isDir: boolean): string => {
  if (isDir) return 'text-primary dark:text-blue-400';
  
  const ext = fileName.split('.').pop()?.toLowerCase();
  switch (ext) {
    case 'pdf':
      return 'text-red-500 dark:text-red-400';
    case 'png':
    case 'jpg':
    case 'jpeg':
    case 'gif':
    case 'svg':
      return 'text-purple-500 dark:text-purple-400';
    case 'zip':
    case 'rar':
    case '7z':
      return 'text-amber-500 dark:text-amber-400';
    case 'mp4':
    case 'avi':
    case 'mov':
    case 'mkv':
      return 'text-blue-500 dark:text-indigo-400';
    default:
      return 'text-[#616f89] dark:text-text-muted';
  }
};

export const FileList: React.FC<FileListProps> = ({
  files,
  resetKey,
  hasMore,
  loadingMore,
  onLoadMore,
  onNavigate,
  onRefresh,
  onError,
}) => {
  const [copiedPath, setCopiedPath] = useState<string | null>(null);
  const [renameTarget, setRenameTarget] = useState<FileInfo | null>(null);
  const [renameName, setRenameName] = useState('');
  const [renameError, setRenameError] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(false);
  const renameInputRef = useRef<HTMLInputElement>(null);
  
  // Ensure files is always an array
  const fileList = Array.isArray(files) ? files : [];
  const rowHeight = 56;
  const overscan = 10;
  const scrollRef = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewportHeight, setViewportHeight] = useState(480);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const update = () => setViewportHeight(el.clientHeight);
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, [fileList.length]);

  useEffect(() => {
    setScrollTop(0);
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
  }, [resetKey]);

  const maybeLoadMore = (el: HTMLDivElement) => {
    if (!hasMore || loadingMore) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < rowHeight * 8) {
      onLoadMore();
    }
  };

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    maybeLoadMore(el);
  }, [fileList.length, hasMore, loadingMore, viewportHeight, onLoadMore]);

  const startIndex = Math.max(0, Math.floor(scrollTop / rowHeight) - overscan);
  const visibleCount = Math.ceil(viewportHeight / rowHeight) + overscan * 2;
  const endIndex = Math.min(fileList.length, startIndex + visibleCount);
  const visibleFiles = fileList.slice(startIndex, endIndex);

  const openFile = (path: string) => {
    window.open(getDownloadUrl(path), '_blank', 'noopener,noreferrer');
  };

  const downloadBlob = async (url: string, filename: string) => {
    const response = await fetch(url, {
      method: 'GET',
      headers: {
        Accept: '*/*',
      },
    });
    if (!response.ok) {
      throw new Error(`下载失败: ${response.status} ${response.statusText}`);
    }
    const blob = await response.blob();
    const blobUrl = window.URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = blobUrl;
    link.download = filename;
    link.style.display = 'none';
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    window.URL.revokeObjectURL(blobUrl);
  };

  const handleDelete = async (path: string, name: string) => {
    if (!confirm(`确定要删除 "${name}" 吗？`)) {
      return;
    }

    try {
      await deleteFile(path);
      onRefresh();
    } catch (error) {
      const errorMessage = error instanceof Error ? error.message : '删除失败';
      onError(errorMessage);
    }
  };

  useEffect(() => {
    if (renameTarget) {
      renameInputRef.current?.focus();
      renameInputRef.current?.select();
    }
  }, [renameTarget]);

  const openRename = (file: FileInfo) => {
    setRenameTarget(file);
    setRenameName(file.name);
    setRenameError(null);
  };

  const closeRename = () => {
    if (renaming) return;
    setRenameTarget(null);
    setRenameName('');
    setRenameError(null);
  };

  const submitRename = async () => {
    if (!renameTarget) return;
    const name = renameName.trim();
    if (!name) {
      setRenameError('请输入文件夹名称');
      return;
    }
    if (name === '.' || name === '..' || name.includes('/') || name.includes('\\')) {
      setRenameError('文件夹名称不能包含 / 或 \\');
      return;
    }
    if (name === renameTarget.name) {
      closeRename();
      return;
    }

    setRenaming(true);
    setRenameError(null);
    try {
      await renameFolder(renameTarget.path, name);
      setRenameTarget(null);
      setRenameName('');
      onRefresh();
    } catch (err) {
      const message = err instanceof Error ? err.message : '重命名失败';
      if (message.includes('409') || /exist/i.test(message)) {
        setRenameError('文件夹已存在');
      } else if (message.includes('400') || /invalid/i.test(message)) {
        setRenameError('文件夹名称无效');
      } else {
        setRenameError(message);
      }
    } finally {
      setRenaming(false);
    }
  };

  const handleShare = async (file: FileInfo) => {
    // Generate share URL
    const baseUrl = getBaseUrl();
    let shareUrl: string;
    
    if (file.is_dir) {
      // For directories, share the list URL
      shareUrl = `${baseUrl}?path=${encodeURIComponent(file.path)}`;
    } else {
      // For files, share the download URL
      shareUrl = `${baseUrl}${getDownloadUrl(file.path)}`;
    }

    // Try modern Clipboard API first (works in secure contexts: HTTPS or localhost)
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(shareUrl);
        setCopiedPath(file.path);
        setTimeout(() => {
          setCopiedPath(null);
        }, 2000);
        return;
      } catch (clipboardError) {
        console.warn('Clipboard API failed, trying fallback:', clipboardError);
        // Fall through to fallback method
      }
    }

    // Fallback: Use traditional execCommand method (works in HTTP contexts)
    try {
      const textArea = document.createElement('textarea');
      textArea.value = shareUrl;
      textArea.style.position = 'fixed';
      textArea.style.left = '-999999px';
      textArea.style.top = '-999999px';
      textArea.style.opacity = '0';
      document.body.appendChild(textArea);
      textArea.focus();
      textArea.select();

      const successful = document.execCommand('copy');
      document.body.removeChild(textArea);
      
      if (successful) {
        setCopiedPath(file.path);
        setTimeout(() => {
          setCopiedPath(null);
        }, 2000);
      } else {
        throw new Error('execCommand failed');
      }
    } catch (error) {
      console.error('Share error:', error);
      // Last resort: show prompt for manual copy
      const userConfirmed = window.prompt(
        '无法自动复制到剪贴板，请手动复制以下链接：',
        shareUrl
      );
      
      if (userConfirmed !== null) {
        // User copied from prompt, show success feedback
        setCopiedPath(file.path);
        setTimeout(() => {
          setCopiedPath(null);
        }, 2000);
      } else {
        // User cancelled
        onError('复制链接失败，请手动复制');
      }
    }
  };

  if (fileList.length === 0) {
    return (
      <div className="bg-white dark:bg-[#1a2130] rounded-xl border border-[#f0f2f4] dark:border-[#2d3748] p-8 text-center">
        <span className="material-symbols-outlined text-4xl text-[#616f89] dark:text-text-muted mb-2">
          folder_open
        </span>
        <p className="text-[#616f89] dark:text-text-muted">目录为空</p>
        <p className="text-sm text-[#616f89] dark:text-text-muted mt-2 opacity-75">
          拖拽文件到左侧区域上传，或点击右上角按钮选择文件
        </p>
      </div>
    );
  }

  return (
    <div className="bg-white dark:bg-[#1a2130] rounded-xl border border-[#f0f2f4] dark:border-[#2d3748] overflow-hidden h-full flex flex-col">
      {/* Table Header */}
      <div className="grid grid-cols-12 gap-4 px-6 py-3 border-b border-[#f0f2f4] dark:border-[#2d3748] text-xs font-bold text-[#616f89] dark:text-text-muted uppercase tracking-wider bg-white/5">
        <div className="col-span-5 flex items-center gap-2">
          <input
            className="rounded text-primary focus:ring-primary border-[#d1d5db] dark:bg-dark-main dark:border-dark-border"
            type="checkbox"
          />
          Name
        </div>
        <div className="col-span-2">Size</div>
        <div className="col-span-3">Last Modified</div>
        <div className="col-span-2 text-right px-4">Actions</div>
      </div>

      {/* Table Body */}
      <div
        ref={scrollRef}
        className="flex-1 overflow-auto"
        onScroll={(e) => {
          setScrollTop(e.currentTarget.scrollTop);
          maybeLoadMore(e.currentTarget);
        }}
      >
      <div style={{ height: fileList.length * rowHeight, position: 'relative' }}>
      <div style={{ transform: `translateY(${startIndex * rowHeight}px)` }}>
        {visibleFiles.map((file) => (
          <div
            key={file.path}
            className="grid grid-cols-12 gap-4 px-6 hover:bg-gray-50 dark:hover:bg-white/5 transition-colors items-center list-row cursor-pointer border-b border-[#f0f2f4] dark:border-dark-border"
            style={{ height: rowHeight }}
            onClick={() => {
              if (file.is_dir) {
                onNavigate(file.path);
                return;
              }
              if (isInlinePreview(file.name)) {
                openFile(file.path);
              }
            }}
          >
            <div className="col-span-5 flex items-center gap-4">
              <input
                className="rounded text-primary focus:ring-primary border-[#d1d5db] dark:bg-dark-main dark:border-dark-border"
                type="checkbox"
                onClick={(e) => e.stopPropagation()}
              />
              <div className="flex items-center gap-3">
                <span
                  className={`material-symbols-outlined ${getFileIconColor(
                    file.name,
                    file.is_dir
                  )}`}
                >
                  {getFileIcon(file.name, file.is_dir)}
                </span>
                <span className="text-sm font-semibold text-[#111318] dark:text-white truncate">
                  {file.name}
                </span>
              </div>
            </div>
            <div className="col-span-2 text-sm text-[#616f89] dark:text-text-muted">
              {file.is_dir ? '-' : formatSize(file.size)}
            </div>
            <div className="col-span-3 text-sm text-[#616f89] dark:text-text-muted">
              {formatDate(file.mod_time)}
            </div>
            <div
              className="col-span-2 flex justify-end items-center gap-3 px-4 row-actions"
              onClick={(e) => e.stopPropagation()}
            >
              {file.is_dir ? (
                <button
                  className="text-[#616f89] dark:text-text-muted hover:text-primary transition-colors"
                  title="Download ZIP"
                  onClick={async (e) => {
                    e.stopPropagation();
                    try {
                      await downloadBlob(getZipUrl(file.path), `${file.name}.zip`);
                    } catch (error) {
                      console.error('Download ZIP error:', error);
                      const errorMessage = error instanceof Error ? error.message : '下载失败';
                      onError(errorMessage);
                    }
                  }}
                >
                  <span className="material-symbols-outlined text-xl">folder_zip</span>
                </button>
              ) : (
                <>
                  {isInlinePreview(file.name) && (
                    <button
                      className="text-[#616f89] dark:text-text-muted hover:text-primary transition-colors"
                      title="查看"
                      onClick={(e) => {
                        e.stopPropagation();
                        openFile(file.path);
                      }}
                    >
                      <span className="material-symbols-outlined text-xl">visibility</span>
                    </button>
                  )}
                  <button
                    className="text-[#616f89] dark:text-text-muted hover:text-primary transition-colors"
                    title="下载"
                    onClick={async (e) => {
                      e.stopPropagation();
                      try {
                        await downloadBlob(getDownloadUrl(file.path), file.name);
                      } catch (error) {
                        console.error('Download error:', error);
                        const errorMessage = error instanceof Error ? error.message : '下载失败';
                        onError(errorMessage);
                      }
                    }}
                  >
                    <span className="material-symbols-outlined text-xl">download</span>
                  </button>
                </>
              )}
              {file.is_dir && (
                <button
                  className="text-[#616f89] dark:text-text-muted hover:text-primary transition-colors"
                  title="重命名"
                  onClick={(e) => {
                    e.stopPropagation();
                    openRename(file);
                  }}
                >
                  <span className="material-symbols-outlined text-xl">drive_file_rename_outline</span>
                </button>
              )}
              <button
                className={`text-[#616f89] dark:text-text-muted hover:text-primary transition-colors ${
                  copiedPath === file.path ? 'text-primary' : ''
                }`}
                title={copiedPath === file.path ? '已复制' : '分享'}
                onClick={(e) => {
                  e.stopPropagation();
                  handleShare(file);
                }}
              >
                <span className="material-symbols-outlined text-xl">
                  {copiedPath === file.path ? 'check_circle' : 'share'}
                </span>
              </button>
              <button
                className="text-[#616f89] dark:text-text-muted hover:text-red-500 transition-colors"
                title="Delete"
                onClick={() => handleDelete(file.path, file.name)}
              >
                <span className="material-symbols-outlined text-xl">delete</span>
              </button>
            </div>
          </div>
        ))}
      </div>
      </div>
      </div>
      {(hasMore || loadingMore) && (
        <div className="px-6 py-2 text-center text-xs text-[#616f89] dark:text-text-muted border-t border-[#f0f2f4] dark:border-[#2d3748]">
          {loadingMore ? '加载更多...' : '向下滚动加载更多'}
        </div>
      )}

      {renameTarget && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 px-4"
          onClick={closeRename}
        >
          <div
            className="w-full max-w-sm rounded-xl border border-[#f0f2f4] dark:border-[#2d3748] bg-white dark:bg-[#1a2130] p-5 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-labelledby="rename-folder-title"
          >
            <h3 id="rename-folder-title" className="text-base font-semibold text-[#111318] dark:text-white">
              修改文件夹名称
            </h3>
            <input
              ref={renameInputRef}
              type="text"
              value={renameName}
              placeholder="请输入文件夹名称"
              className="mt-4 w-full rounded-lg border border-[#f0f2f4] dark:border-[#2d3748] bg-background-light dark:bg-[#101622] px-3 py-2 text-sm text-[#111318] dark:text-white outline-none focus:border-primary"
              onChange={(e) => {
                setRenameName(e.target.value);
                if (renameError) setRenameError(null);
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  void submitRename();
                } else if (e.key === 'Escape') {
                  e.preventDefault();
                  closeRename();
                }
              }}
              disabled={renaming}
            />
            {renameError && (
              <p className="mt-2 text-sm text-red-600 dark:text-red-400">{renameError}</p>
            )}
            <div className="mt-5 flex justify-end gap-2">
              <button
                type="button"
                className="px-4 py-2 rounded-lg text-sm font-medium text-[#616f89] dark:text-text-muted hover:bg-gray-100 dark:hover:bg-white/10 transition-colors"
                onClick={closeRename}
                disabled={renaming}
              >
                取消
              </button>
              <button
                type="button"
                className="px-4 py-2 rounded-lg text-sm font-medium bg-primary text-white hover:bg-primary/90 disabled:opacity-50 transition-colors"
                onClick={() => void submitRename()}
                disabled={renaming || renameName.trim() === '' || renameName.trim() === renameTarget.name}
              >
                {renaming ? '保存中...' : '确定'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
