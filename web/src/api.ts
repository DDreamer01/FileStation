import type { APIToken, AuditEvent, AuthStatus, DiskInfo, FileEntry, Share } from './types';

class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export { ApiError };

async function req<T>(url: string, opts: RequestInit = {}): Promise<T> {
  const res = await fetch(url, {
    credentials: 'same-origin',
    ...opts,
  });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const data = await res.json();
      if (data?.error) msg = data.error;
    } catch {
      // ignore non-json error body
    }
    throw new ApiError(res.status, msg);
  }
  if (res.status === 204) return undefined as T;
  return res.json();
}

export const api = {
  authStatus: () => req<AuthStatus>('/api/v1/auth/status'),
  setup: (username: string, password: string) =>
    req<{ ok: boolean; username: string }>('/api/v1/auth/setup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    }),
  login: (username: string, password: string) =>
    req<{ ok: boolean; username: string; csrf_token: string; next: string }>('/api/v1/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    }),
  logout: () => req<{ ok: boolean }>('/api/v1/auth/logout', { method: 'POST' }),
  changePassword: (current_password: string, new_password: string) =>
    req<{ ok: boolean }>('/api/v1/auth/password', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ current_password, new_password }),
    }),

  list: (path: string, dirsOnly = false) =>
    req<{ path: string; entries: FileEntry[]; disk?: DiskInfo }>(
      `/api/v1/list?path=${encodeURIComponent(path)}${dirsOnly ? '&dirs=1' : ''}`
    ),
  search: (q: string, path: string) =>
    req<{ query: string; results: FileEntry[]; truncated: boolean }>(
      `/api/v1/search?q=${encodeURIComponent(q)}&path=${encodeURIComponent(path)}`
    ),
  mkdir: (path: string) =>
    req<{ ok: boolean; path: string }>('/api/v1/fs/mkdir', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path }),
    }),
  move: (from: string, to: string) =>
    req<{ ok: boolean }>('/api/v1/fs/move', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ from, to }),
    }),
  copy: (from: string, to: string) =>
    req<{ ok: boolean }>('/api/v1/fs/copy', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ from, to }),
    }),
  bulkDelete: (paths: string[]) =>
    req<{ deleted: string[]; errors: { path: string; error: string }[] }>('/api/v1/fs/delete', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ paths }),
    }),
  createArchive: (paths: string[]) =>
    req<{ key: string; filename: string }>('/api/v1/archive', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ paths }),
    }),

  // Resumable upload protocol
  uploadCreate: (path: string, size: number) =>
    req<{ id?: string; path: string; offset: number; total_size: number; done: boolean }>('/api/v1/uploads', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path, size }),
    }),
  uploadStatus: async (id: string): Promise<number> => {
    const res = await fetch(`/api/v1/uploads/${id}`, { method: 'HEAD', credentials: 'same-origin' });
    if (!res.ok) throw new ApiError(res.status, 'Upload session unavailable');
    return parseInt(res.headers.get('Upload-Offset') || '0', 10);
  },
  uploadPatch: (id: string, offset: number, chunk: Blob) =>
    req<{ id: string; offset: number; total_size: number; done: boolean }>(`/api/v1/uploads/${id}`, {
      method: 'PATCH',
      headers: { 'Upload-Offset': String(offset), 'Content-Type': 'application/octet-stream' },
      body: chunk,
    }),
  uploadAbort: (id: string) =>
    fetch(`/api/v1/uploads/${id}`, { method: 'DELETE', credentials: 'same-origin' }),

  // Tokens
  listTokens: () => req<{ tokens: APIToken[] }>('/api/v1/tokens'),
  createToken: (body: {
    name: string;
    scope_path: string;
    can_read: boolean;
    can_write: boolean;
    can_delete: boolean;
    expires_days: number;
  }) =>
    req<{ token: APIToken; raw_token: string }>('/api/v1/tokens', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  deleteToken: (id: number) => req<{ ok: boolean }>(`/api/v1/tokens/${id}`, { method: 'DELETE' }),

  // Shares
  listShares: () => req<{ shares: Share[] }>('/api/v1/shares'),
  createShare: (body: {
    path: string;
    password?: string;
    expires_hours?: number;
    max_downloads?: number;
    allow_upload?: boolean;
    note?: string;
  }) =>
    req<{ share: Share; url: string }>('/api/v1/shares', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  deleteShare: (id: number) => req<{ ok: boolean }>(`/api/v1/shares/${id}`, { method: 'DELETE' }),

  // Public share routes
  shareList: (token: string, sub = '/') =>
    req<{
      is_dir: boolean;
      name: string;
      sub?: string;
      size?: number;
      modified?: number;
      category?: string;
      entries?: FileEntry[];
      note: string;
      allow_upload: boolean;
    }>(`/s/${encodeURIComponent(token)}/list?sub=${encodeURIComponent(sub)}`),
  shareAuth: (token: string, password: string) =>
    req<{ ok: boolean }>(`/s/${encodeURIComponent(token)}/auth`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password }),
    }),

  // Audit
  listAudit: () => req<{ events: AuditEvent[] }>('/api/v1/audit'),
};
