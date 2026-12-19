export type Category = 'dir' | 'video' | 'audio' | 'image' | 'pdf' | 'archive' | 'text' | 'file';

export interface FileEntry {
  name: string;
  path: string;
  type: 'dir' | 'file';
  category: Category;
  size: number;
  modified: number;
  ext?: string;
  children?: number;
  has_dirs?: boolean;
}

export interface DiskInfo {
  total: number;
  used: number;
  free: number;
  pct: number;
}

export interface AuthStatus {
  needs_setup: boolean;
  authenticated: boolean;
  is_admin: boolean;
  actor: string;
  public_read: boolean;
  allow_dotfiles: boolean;
  max_upload: number;
  has_ffmpeg: boolean;
  csrf_token: string;
  base_url: string;
}

export interface APIToken {
  id: number;
  name: string;
  prefix_hint: string;
  scope_path: string;
  can_read: boolean;
  can_write: boolean;
  can_delete: boolean;
  expires_at: number | null;
  last_used_at: number | null;
  created_at: number;
}

export interface Share {
  id: number;
  token: string;
  path: string;
  is_dir: boolean;
  has_password: boolean;
  allow_upload: boolean;
  downloads: number;
  max_downloads: number;
  expires_at: number | null;
  created_at: number;
  note: string;
}

export interface AuditEvent {
  id: number;
  actor: string;
  action: string;
  path: string;
  ip: string;
  created_at: number;
}

export interface UploadTask {
  id: string;
  uploadId?: string;
  file: File;
  targetPath: string;
  offset: number;
  total: number;
  status: 'queued' | 'uploading' | 'done' | 'error' | 'aborted';
  error?: string;
}

export interface Toast {
  id: number;
  message: string;
  kind: 'info' | 'success' | 'error';
}
