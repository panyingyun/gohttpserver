// Utility functions

export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(2)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

const inlineExtensions = new Set([
  'jpg', 'jpeg', 'jpe', 'jfif', 'png', 'gif', 'webp', 'bmp', 'ico', 'svg', 'avif',
  'pdf',
  'txt', 'log', 'csv', 'md', 'json', 'xml', 'html', 'htm', 'css', 'js', 'mjs',
  'mp3', 'wav', 'ogg', 'm4a', 'mp4', 'webm', 'ogv',
]);

// isInlinePreview reports whether the browser can open this file from its extension.
export function isInlinePreview(fileName: string): boolean {
  const ext = fileName.split('.').pop()?.toLowerCase() ?? '';
  if (ext === '' || ext === fileName.toLowerCase()) return false;
  return inlineExtensions.has(ext);
}

export function formatDate(dateString: string): string {
  if (!dateString) return '';
  const date = new Date(dateString);
  if (Number.isNaN(date.getTime())) return dateString;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}
