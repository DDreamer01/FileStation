import { useCallback, useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { api, ApiError } from './api';
import type { AuthStatus, DiskInfo, FileEntry, Toast, UploadTask } from './types';
import {
  IconClose, IconDownload, IconFilePlus, IconFolder, IconFolderPlus, IconGrid,
  IconHome, IconKey, IconList, IconLogout, IconMenu, IconMoon, IconMove,
  IconSearch, IconSettings, IconShare, IconShield, IconSun, IconTrash, IconUpload,
} from './icons';
import { copyToClipboard, fileURL, humanSize, joinPath } from './utils';
import { FileList } from './components/FileList';
import { MediaViewer } from './components/MediaViewer';
import { MoveModal, ShareModal, TextPromptModal } from './components/Modals';
import { SettingsPanel, SharesPanel, TokensPanel } from './components/AdminPanels';
import { ShareView } from './components/ShareView';

type Tab = 'files' | 'shares' | 'tokens' | 'settings';
const CHUNK_SIZE = 4 * 1024 * 1024; // 4 MiB chunks for resumable uploads

function useToasts() {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const notify = useCallback((message: string, kind: Toast['kind'] = 'info') => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t.slice(-3), { id, message, kind }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 3200);
  }, []);
  return { toasts, notify };
}

export function App() {
  const { toasts, notify } = useToasts();
  const [theme, setTheme] = useState<'dark' | 'light'>(() =>
    (localStorage.getItem('fs_theme') as 'dark' | 'light') || 'dark'
  );
  const [status, setStatus] = useState<AuthStatus | null>(null);
  const [loadErr, setLoadErr] = useState('');

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    localStorage.setItem('fs_theme', theme);
  }, [theme]);

  const shareMatch = window.location.pathname.match(/^\/s\/([^/]+)/);

  const refreshAuth = useCallback(async () => {
    try {
      const s = await api.authStatus();
      setStatus(s);
    } catch (e) {
      setLoadErr((e as Error).message);
    }
  }, []);

  useEffect(() => {
    if (!shareMatch) void refreshAuth();
  }, []);

  if (shareMatch) {
    return (
      <>
        <ShareView token={decodeURIComponent(shareMatch[1])} notify={notify} />
        <ToastHost toasts={toasts} />
      </>
    );
  }

  if (loadErr) return <div class="center-screen"><div class="auth-card"><div class="err-banner">{loadErr}</div></div></div>;
  if (!status) return <div class="center-screen"><div style={{ color: 'var(--text2)' }}>Loading FileStation...</div></div>;

  if (status.needs_setup) {
    return (
      <>
        <AuthScreen mode="setup" onDone={refreshAuth} />
        <ToastHost toasts={toasts} />
      </>
    );
  }

  if (!status.authenticated && !status.public_read) {
    return (
      <>
        <AuthScreen mode="login" onDone={refreshAuth} />
        <ToastHost toasts={toasts} />
      </>
    );
  }

  if (window.location.pathname === '/login' && !status.authenticated) {
    return (
      <>
        <AuthScreen mode="login" onDone={() => { window.history.replaceState({}, '', '/'); void refreshAuth(); }} />
        <ToastHost toasts={toasts} />
      </>
    );
  }

  return (
    <>
      <Explorer
        status={status}
        theme={theme}
        onToggleTheme={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
        onAuthChange={refreshAuth}
        notify={notify}
      />
      <ToastHost toasts={toasts} />
    </>
  );
}

function ToastHost({ toasts }: { toasts: Toast[] }) {
  if (!toasts.length) return null;
  return (
    <div class="toasts">
      {toasts.map((t) => <div key={t.id} class={`toast ${t.kind}`}>{t.message}</div>)}
    </div>
  );
}

function AuthScreen({ mode, onDone }: { mode: 'setup' | 'login'; onDone: () => void }) {
  const [username, setUsername] = useState(mode === 'setup' ? 'admin' : '');
  const [password, setPassword] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);

  const submit = async (ev: Event) => {
    ev.preventDefault();
    setErr('');
    setBusy(true);
    try {
      if (mode === 'setup') await api.setup(username, password);
      else await api.login(username, password);
      onDone();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div class="center-screen">
      <div class="auth-card">
        <div class="brand-row">
          <span class="brand-mark"><IconFolder size={17} /></span>
          FileStation
        </div>
        <p class="auth-sub">
          {mode === 'setup'
            ? 'First-run setup: create your administrator account.'
            : 'Sign in to manage and share your files.'}
        </p>
        {err && <div class="err-banner">{err}</div>}
        <form onSubmit={submit}>
          <div class="field">
            <label>Username</label>
            <input class="input" autoComplete="username" value={username} autoFocus={mode === 'login'} onInput={(ev) => setUsername((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <div class="field">
            <label>Password</label>
            <input class="input" type="password" autoComplete={mode === 'setup' ? 'new-password' : 'current-password'} value={password} autoFocus={mode === 'setup'} onInput={(ev) => setPassword((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <button class="btn btn-primary btn-block" type="submit" disabled={busy || !username || !password}>
            {busy ? 'Please wait...' : mode === 'setup' ? 'Create admin account' : 'Sign in'}
          </button>
        </form>
        {mode === 'setup' && (
          <div style={{ marginTop: 14, fontSize: 12, color: 'var(--text3)', display: 'flex', gap: 6, alignItems: 'center' }}>
            <IconShield size={13} /> Passwords are hashed with Argon2id and stored in SQLite.
          </div>
        )}
      </div>
    </div>
  );
}

function Explorer({
  status,
  theme,
  onToggleTheme,
  onAuthChange,
  notify,
}: {
  status: AuthStatus;
  theme: 'dark' | 'light';
  onToggleTheme: () => void;
  onAuthChange: () => void;
  notify: (m: string, k?: 'info' | 'success' | 'error') => void;
}) {
  const [tab, setTab] = useState<Tab>('files');
  const [currentPath, setCurrentPath] = useState('/');
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [disk, setDisk] = useState<DiskInfo | null>(null);
  const [view, setView] = useState<'list' | 'grid'>(() => (localStorage.getItem('fs_view') as 'list' | 'grid') || 'list');
  const [sortKey, setSortKey] = useState<'name' | 'size' | 'modified'>('name');
  const [sortAsc, setSortAsc] = useState(true);
  const [catFilter, setCatFilter] = useState<string>('all');
  const [searchQ, setSearchQ] = useState('');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const [showLogin, setShowLogin] = useState(false);

  const [viewer, setViewer] = useState<{ entry: FileEntry; edit?: boolean } | null>(null);
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [newFileOpen, setNewFileOpen] = useState(false);
  const [renameEntry, setRenameEntry] = useState<FileEntry | null>(null);
  const [movePaths, setMovePaths] = useState<string[] | null>(null);
  const [shareEntry, setShareEntry] = useState<FileEntry | null>(null);
  const [deletePaths, setDeletePaths] = useState<string[] | null>(null);
  const [uploads, setUploads] = useState<UploadTask[]>([]);

  const fileInputRef = useRef<HTMLInputElement>(null);
  const searchTimer = useRef<number | null>(null);

  const loadDir = useCallback(async (p: string) => {
    try {
      const d = await api.list(p);
      setCurrentPath(d.path);
      setEntries(d.entries);
      if (d.disk) setDisk(d.disk);
      setSelected(new Set());
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        onAuthChange();
      } else {
        notify((e as Error).message, 'error');
      }
    }
  }, [notify, onAuthChange]);

  useEffect(() => {
    void loadDir('/');
  }, []);

  useEffect(() => {
    localStorage.setItem('fs_view', view);
  }, [view]);

  const navigate = (p: string) => {
    setTab('files');
    setSearchQ('');
    setSidebarOpen(false);
    void loadDir(p);
  };

  useEffect(() => {
    if (searchTimer.current) window.clearTimeout(searchTimer.current);
    const q = searchQ.trim();
    if (!q) {
      void loadDir(currentPath);
      return;
    }
    searchTimer.current = window.setTimeout(async () => {
      try {
        const d = await api.search(q, currentPath);
        setEntries(d.results);
      } catch (e) {
        notify((e as Error).message, 'error');
      }
    }, 280);
  }, [searchQ]);

  const displayed = useMemo(() => {
    let list = entries;
    if (catFilter !== 'all') {
      list = list.filter((e) => e.type === 'dir' || e.category === catFilter);
    }
    const dirs = list.filter((e) => e.type === 'dir');
    const files = list.filter((e) => e.type === 'file');
    const cmp = (a: FileEntry, b: FileEntry) => {
      let av: string | number = a[sortKey];
      let bv: string | number = b[sortKey];
      if (typeof av === 'string') av = av.toLowerCase();
      if (typeof bv === 'string') bv = bv.toLowerCase();
      if (av < bv) return sortAsc ? -1 : 1;
      if (av > bv) return sortAsc ? 1 : -1;
      return 0;
    };
    return [...dirs.sort(cmp), ...files.sort(cmp)];
  }, [entries, catFilter, sortKey, sortAsc]);

  // Resumable chunked uploads
  const enqueueUploads = useCallback(async (items: { file: File; targetPath: string }[]) => {
    if (!items.length || !status.is_admin) return;
    const tasks: UploadTask[] = items.map((it) => ({
      id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
      file: it.file,
      targetPath: it.targetPath,
      offset: 0,
      total: it.file.size,
      status: 'queued',
    }));
    setUploads((prev) => [...prev, ...tasks]);

    const patchTask = (id: string, patch: Partial<UploadTask>) => {
      setUploads((prev) => prev.map((t) => (t.id === id ? { ...t, ...patch } : t)));
    };

    for (const task of tasks) {
      try {
        patchTask(task.id, { status: 'uploading' });
        const created = await api.uploadCreate(task.targetPath, task.file.size);
        if (created.done || !created.id) {
          patchTask(task.id, { status: 'done', offset: task.file.size });
          continue;
        }
        patchTask(task.id, { uploadId: created.id });
        let offset = created.offset;
        while (offset < task.file.size) {
          const end = Math.min(offset + CHUNK_SIZE, task.file.size);
          const slice = task.file.slice(offset, end);
          try {
            const res = await api.uploadPatch(created.id, offset, slice);
            offset = res.offset;
            patchTask(task.id, { offset });
          } catch {
            // Query server for authoritative offset and retry once (true resume).
            offset = await api.uploadStatus(created.id);
            const retrySlice = task.file.slice(offset, Math.min(offset + CHUNK_SIZE, task.file.size));
            const res = await api.uploadPatch(created.id, offset, retrySlice);
            offset = res.offset;
            patchTask(task.id, { offset });
          }
        }
        patchTask(task.id, { status: 'done', offset: task.file.size });
      } catch (e) {
        patchTask(task.id, { status: 'error', error: (e as Error).message });
        notify(`Failed: ${task.file.name}`, 'error');
      }
    }
    void loadDir(currentPath);
  }, [status.is_admin, currentPath, loadDir, notify]);

  // Paste-to-upload
  useEffect(() => {
    if (!status.is_admin) return;
    const onPaste = (ev: ClipboardEvent) => {
      const el = ev.target as HTMLElement | null;
      if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA')) return;
      const items = ev.clipboardData?.items;
      if (!items) return;
      const picked: { file: File; targetPath: string }[] = [];
      for (const it of Array.from(items)) {
        if (it.kind !== 'file') continue;
        const f = it.getAsFile();
        if (!f) continue;
        const ext = f.type ? '.' + f.type.split('/')[1] : '.png';
        const fname = f.name && f.name !== 'image.png' ? f.name : `paste_${Date.now()}${ext}`;
        picked.push({ file: f, targetPath: joinPath(currentPath, fname) });
      }
      if (picked.length) void enqueueUploads(picked);
    };
    window.addEventListener('paste', onPaste);
    return () => window.removeEventListener('paste', onPaste);
  }, [status.is_admin, currentPath, enqueueUploads]);

  const handleDataTransfer = async (dt: DataTransfer, targetDir: string) => {
    const collected: { file: File; targetPath: string }[] = [];
    const traverse = async (entry: FileSystemEntry, rel: string): Promise<void> => {
      if (entry.isFile) {
        const f = await new Promise<File>((res) => (entry as FileSystemFileEntry).file(res));
        collected.push({ file: f, targetPath: joinPath(targetDir, rel + f.name) });
      } else if (entry.isDirectory) {
        const reader = (entry as FileSystemDirectoryEntry).createReader();
        const readBatch = () => new Promise<FileSystemEntry[]>((res) => reader.readEntries(res));
        let batch = await readBatch();
        while (batch.length) {
          for (const child of batch) await traverse(child, rel + entry.name + '/');
          batch = await readBatch();
        }
      }
    };
    const items = Array.from(dt.items || []);
    const entriesAPI = items.map((i) => i.webkitGetAsEntry?.()).filter(Boolean) as FileSystemEntry[];
    if (entriesAPI.length) {
      for (const ent of entriesAPI) await traverse(ent, '');
    } else {
      for (const f of Array.from(dt.files || [])) {
        collected.push({ file: f, targetPath: joinPath(targetDir, f.name) });
      }
    }
    if (collected.length) void enqueueUploads(collected);
  };

  const downloadZip = async (paths: string[]) => {
    try {
      const res = await api.createArchive(paths);
      const a = document.createElement('a');
      a.href = `/api/v1/archive/${encodeURIComponent(res.key)}`;
      a.download = res.filename;
      a.click();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  const copyFileLink = async (e: FileEntry) => {
    const origin = status.base_url || window.location.origin;
    const url = origin + fileURL(e.path);
    if (await copyToClipboard(url)) notify('Link copied', 'success');
    else notify(url, 'info');
  };

  const crumbs = currentPath.split('/').filter(Boolean);
  const diskPct = disk?.pct || 0;

  return (
    <div class="shell">
      <header class="topbar">
        <button class="btn-icon menu-btn" onClick={() => setSidebarOpen((o) => !o)} aria-label="Menu">
          <IconMenu size={18} />
        </button>
        <div class="brand-row" style={{ cursor: 'pointer' }} onClick={() => navigate('/')}>
          <span class="brand-mark"><IconFolder size={16} /></span>
          <span class="hide-mobile">FileStation</span>
        </div>
        <nav class="breadcrumbs">
          <span class={`crumb${currentPath === '/' && tab === 'files' ? ' current' : ''}`} onClick={() => navigate('/')}>~</span>
          {crumbs.map((seg, i) => {
            const p = '/' + crumbs.slice(0, i + 1).join('/');
            return (
              <>
                <span class="crumb-sep">/</span>
                <span class={`crumb${i === crumbs.length - 1 ? ' current' : ''}`} onClick={() => navigate(p)}>{seg}</span>
              </>
            );
          })}
        </nav>
        {tab === 'files' && (
          <div class="search-wrap">
            <IconSearch size={14} />
            <input
              class="search-input"
              placeholder="Search..."
              value={searchQ}
              onInput={(ev) => setSearchQ((ev.currentTarget as HTMLInputElement).value)}
            />
          </div>
        )}
        <button class="btn-icon" title="Toggle theme" onClick={onToggleTheme}>
          {theme === 'dark' ? <IconSun size={16} /> : <IconMoon size={16} />}
        </button>
        {status.is_admin ? (
          <button class="btn-icon" title="Sign out" onClick={async () => { await api.logout(); onAuthChange(); }}>
            <IconLogout size={16} />
          </button>
        ) : (
          <button class="btn btn-primary btn-sm" onClick={() => setShowLogin(true)}>Sign in</button>
        )}
      </header>

      <div class="body-wrap">
        <div class={`scrim${sidebarOpen ? ' open' : ''}`} onClick={() => setSidebarOpen(false)} />
        <aside class={`sidebar${sidebarOpen ? ' open' : ''}`}>
          <button class={`nav-item${tab === 'files' ? ' active' : ''}`} onClick={() => navigate('/')}>
            <IconHome size={16} /> <span class="nav-label">Files</span>
          </button>
          {status.is_admin && (
            <>
              <div class="nav-section">Manage</div>
              <button class={`nav-item${tab === 'shares' ? ' active' : ''}`} onClick={() => { setTab('shares'); setSidebarOpen(false); }}>
                <IconShare size={16} /> <span class="nav-label">Shared Links</span>
              </button>
              <button class={`nav-item${tab === 'tokens' ? ' active' : ''}`} onClick={() => { setTab('tokens'); setSidebarOpen(false); }}>
                <IconKey size={16} /> <span class="nav-label">API Tokens</span>
              </button>
              <button class={`nav-item${tab === 'settings' ? ' active' : ''}`} onClick={() => { setTab('settings'); setSidebarOpen(false); }}>
                <IconSettings size={16} /> <span class="nav-label">Settings</span>
              </button>
            </>
          )}
          {disk && (
            <div class="disk-card">
              <div class="disk-meta">
                <span>Storage</span>
                <span class="mono">{diskPct.toFixed(0)}%</span>
              </div>
              <div class="progress-track">
                <div class={`progress-fill${diskPct > 90 ? ' danger' : diskPct > 75 ? ' warn' : ''}`} style={{ width: `${Math.min(100, diskPct)}%` }} />
              </div>
              <div style={{ fontSize: 11, color: 'var(--text3)', marginTop: 6 }} class="mono">
                {humanSize(disk.used)} / {humanSize(disk.total)}
              </div>
            </div>
          )}
        </aside>

        <main
          class="main-pane"
          onDragOver={(ev) => {
            if (!status.is_admin || tab !== 'files') return;
            ev.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={(ev) => {
            if (ev.currentTarget === ev.target) setDragOver(false);
          }}
          onDrop={(ev) => {
            if (!status.is_admin || tab !== 'files') return;
            ev.preventDefault();
            setDragOver(false);
            if (ev.dataTransfer?.getData('application/x-fs-path')) return;
            if (ev.dataTransfer) void handleDataTransfer(ev.dataTransfer, currentPath);
          }}
        >
          {tab === 'files' && (
            <>
              <div class="toolbar">
                <div class="toolbar-group">
                  {status.is_admin && (
                    <>
                      <button class="btn btn-primary btn-sm" onClick={() => fileInputRef.current?.click()}>
                        <IconUpload size={14} /> Upload
                      </button>
                      <button class="btn btn-outline btn-sm" onClick={() => setMkdirOpen(true)}>
                        <IconFolderPlus size={14} /> New folder
                      </button>
                      <button class="btn btn-outline btn-sm hide-mobile" onClick={() => setNewFileOpen(true)}>
                        <IconFilePlus size={14} /> New file
                      </button>
                      <input
                        ref={fileInputRef}
                        type="file"
                        multiple
                        hidden
                        onChange={(ev) => {
                          const fl = (ev.currentTarget as HTMLInputElement).files;
                          if (fl?.length) {
                            void enqueueUploads(Array.from(fl).map((file) => ({ file, targetPath: joinPath(currentPath, file.name) })));
                          }
                          (ev.currentTarget as HTMLInputElement).value = '';
                        }}
                      />
                    </>
                  )}
                </div>

                <div class="toolbar-group">
                  {['all', 'video', 'image', 'audio', 'text'].map((c) => (
                    <button key={c} class={`pill${catFilter === c ? ' active' : ''}`} onClick={() => setCatFilter(c)}>
                      {c === 'all' ? 'All' : c[0].toUpperCase() + c.slice(1)}
                    </button>
                  ))}
                  <div class="segmented">
                    <button class={view === 'list' ? 'active' : ''} onClick={() => setView('list')} title="List"><IconList size={15} /></button>
                    <button class={view === 'grid' ? 'active' : ''} onClick={() => setView('grid')} title="Grid"><IconGrid size={15} /></button>
                  </div>
                </div>
              </div>

              <div class="scroller">
                {selected.size > 0 && (
                  <div class="bulk-bar">
                    <span style={{ fontSize: 13, fontWeight: 600 }}>{selected.size} selected</span>
                    <button class="btn btn-outline btn-sm" onClick={() => downloadZip(Array.from(selected))}>
                      <IconDownload size={13} /> Download ZIP
                    </button>
                    {status.is_admin && (
                      <>
                        <button class="btn btn-outline btn-sm" onClick={() => setMovePaths(Array.from(selected))}>
                          <IconMove size={13} /> Move
                        </button>
                        <button class="btn btn-danger btn-sm" onClick={() => setDeletePaths(Array.from(selected))}>
                          <IconTrash size={13} /> Delete
                        </button>
                      </>
                    )}
                    <button class="btn btn-ghost btn-sm" onClick={() => setSelected(new Set())}>Clear</button>
                  </div>
                )}

                {status.is_admin && dragOver && (
                  <div class="drop-banner drag">
                    <span>Drop files or folders to upload to <strong class="mono">{currentPath}</strong></span>
                  </div>
                )}

                <FileList
                  entries={displayed}
                  view={view}
                  sortKey={sortKey}
                  sortAsc={sortAsc}
                  onSort={(k) => {
                    if (sortKey === k) setSortAsc((a) => !a);
                    else { setSortKey(k); setSortAsc(true); }
                  }}
                  selected={selected}
                  onToggleSelect={(p) => setSelected((prev) => {
                    const n = new Set(prev);
                    if (n.has(p)) n.delete(p); else n.add(p);
                    return n;
                  })}
                  onToggleAll={(checked) => setSelected(checked ? new Set(displayed.map((e) => e.path)) : new Set())}
                  isAdmin={status.is_admin}
                  onOpen={(e) => {
                    if (e.type === 'dir') navigate(e.path);
                    else if (['image', 'video', 'audio', 'pdf', 'text'].includes(e.category)) setViewer({ entry: e });
                    else {
                      const a = document.createElement('a');
                      a.href = fileURL(e.path);
                      a.download = e.name;
                      a.click();
                    }
                  }}
                  onDownload={(e) => {
                    const a = document.createElement('a');
                    a.href = fileURL(e.path);
                    a.download = e.name;
                    a.click();
                  }}
                  onCopyLink={copyFileLink}
                  onEdit={(e) => setViewer({ entry: e, edit: true })}
                  onRename={(e) => setRenameEntry(e)}
                  onMove={(e) => setMovePaths([e.path])}
                  onShare={(e) => setShareEntry(e)}
                  onDelete={(e) => setDeletePaths([e.path])}
                  onDropMove={async (src, dir) => {
                    try {
                      await api.move(src, joinPath(dir, src.split('/').pop() || ''));
                      notify('Moved', 'success');
                      void loadDir(currentPath);
                    } catch (err) {
                      notify((err as Error).message, 'error');
                    }
                  }}
                  onDropExternal={(dt, dir) => void handleDataTransfer(dt, dir)}
                />
              </div>
            </>
          )}

          {tab === 'shares' && <div class="scroller"><SharesPanel baseURL={status.base_url} notify={notify} /></div>}
          {tab === 'tokens' && <div class="scroller"><TokensPanel baseURL={status.base_url} notify={notify} /></div>}
          {tab === 'settings' && <div class="scroller"><SettingsPanel status={status} notify={notify} /></div>}
        </main>
      </div>

      {uploads.length > 0 && (
        <div class="upload-dock">
          <div class="upload-dock-head">
            <span>Uploads ({uploads.filter((u) => u.status === 'done').length}/{uploads.length})</span>
            <button class="btn-icon" style={{ width: 22, height: 22 }} onClick={() => setUploads([])}>
              <IconClose size={13} />
            </button>
          </div>
          <div class="upload-dock-list">
            {uploads.map((u) => {
              const pct = u.total ? Math.min(100, Math.round((u.offset / u.total) * 100)) : 100;
              return (
                <div key={u.id} class="upload-item">
                  <div class="upload-item-row">
                    <span class="upload-item-name" title={u.targetPath}>{u.file.name}</span>
                    <span class="mono" style={{ color: u.status === 'error' ? 'var(--danger)' : u.status === 'done' ? 'var(--success)' : 'var(--text2)' }}>
                      {u.status === 'done' ? 'Done' : u.status === 'error' ? 'Error' : `${pct}%`}
                    </span>
                  </div>
                  <div class="progress-track">
                    <div class="progress-fill" style={{ width: `${pct}%`, background: u.status === 'error' ? 'var(--danger)' : u.status === 'done' ? 'var(--success)' : undefined }} />
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {viewer && (
        <MediaViewer
          entry={viewer.entry}
          siblings={displayed}
          isAdmin={status.is_admin}
          startInEdit={viewer.edit}
          onNavigate={(e) => setViewer({ entry: e })}
          onCopyLink={copyFileLink}
          onSaved={() => void loadDir(currentPath)}
          onClose={() => setViewer(null)}
          notify={notify}
        />
      )}

      {mkdirOpen && (
        <TextPromptModal
          title="New folder"
          label="Folder name"
          placeholder="my-folder"
          submitLabel="Create"
          onSubmit={async (name) => {
            try { await api.mkdir(joinPath(currentPath, name)); notify('Folder created', 'success'); void loadDir(currentPath); }
            catch (e) { notify((e as Error).message, 'error'); }
          }}
          onClose={() => setMkdirOpen(false)}
        />
      )}

      {newFileOpen && (
        <TextPromptModal
          title="New text file"
          label="Filename"
          placeholder="notes.md"
          submitLabel="Create & edit"
          onSubmit={async (name) => {
            const fp = joinPath(currentPath, name);
            try {
              const res = await fetch(fileURL(fp), { method: 'PUT', credentials: 'same-origin', body: '' });
              if (!res.ok) throw new Error(`HTTP ${res.status}`);
              await loadDir(currentPath);
              setViewer({ entry: { name, path: fp, type: 'file', category: 'text', size: 0, modified: Math.floor(Date.now() / 1000) }, edit: true });
            } catch (e) { notify((e as Error).message, 'error'); }
          }}
          onClose={() => setNewFileOpen(false)}
        />
      )}

      {renameEntry && (
        <TextPromptModal
          title="Rename"
          label="New name"
          initial={renameEntry.name}
          submitLabel="Rename"
          onSubmit={async (newName) => {
            const dir = renameEntry.path.replace(/\/[^/]+$/, '') || '/';
            try {
              await api.move(renameEntry.path, joinPath(dir, newName));
              notify('Renamed', 'success');
              void loadDir(currentPath);
            } catch (e) { notify((e as Error).message, 'error'); }
          }}
          onClose={() => setRenameEntry(null)}
        />
      )}

      {movePaths && (
        <MoveModal paths={movePaths} onDone={() => void loadDir(currentPath)} onClose={() => setMovePaths(null)} notify={notify} />
      )}

      {shareEntry && (
        <ShareModal entry={shareEntry} onClose={() => setShareEntry(null)} notify={notify} />
      )}

      {deletePaths && (
        <TextPromptModal
          title={`Delete ${deletePaths.length} item${deletePaths.length > 1 ? 's' : ''}?`}
          label='Type "delete" to confirm permanent removal'
          placeholder="delete"
          submitLabel="Delete permanently"
          onSubmit={async (v) => {
            if (v.toLowerCase() !== 'delete') { notify('Deletion cancelled', 'info'); return; }
            const r = await api.bulkDelete(deletePaths);
            notify(`Deleted ${r.deleted.length} item(s)`, 'success');
            if (r.errors.length) notify(`${r.errors.length} failed`, 'error');
            void loadDir(currentPath);
          }}
          onClose={() => setDeletePaths(null)}
        />
      )}

      {showLogin && (
        <div class="overlay" onClick={(ev) => { if (ev.target === ev.currentTarget) setShowLogin(false); }}>
          <div style={{ position: 'relative' }}>
            <AuthScreen mode="login" onDone={() => { setShowLogin(false); onAuthChange(); }} />
          </div>
        </div>
      )}
    </div>
  );
}
