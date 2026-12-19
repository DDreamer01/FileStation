import { useEffect, useState } from 'preact/hooks';
import { api, ApiError } from '../api';
import type { FileEntry } from '../types';
import { IconDownload, IconFolder, IconUpload } from '../icons';
import { encPath, humanSize, joinPath } from '../utils';
import { CategoryIcon, FileList } from './FileList';
import { MediaViewer } from './MediaViewer';

export function ShareView({
  token,
  notify,
}: {
  token: string;
  notify: (m: string, k?: 'info' | 'success' | 'error') => void;
}) {
  const [loading, setLoading] = useState(true);
  const [needsPass, setNeedsPass] = useState(false);
  const [password, setPassword] = useState('');
  const [err, setErr] = useState('');
  const [isDir, setIsDir] = useState(false);
  const [name, setName] = useState('');
  const [note, setNote] = useState('');
  const [size, setSize] = useState(0);
  const [category, setCategory] = useState<FileEntry['category']>('file');
  const [sub, setSub] = useState('/');
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [allowUpload, setAllowUpload] = useState(false);
  const [viewer, setViewer] = useState<FileEntry | null>(null);

  const shareURLFor = (p: string, params?: Record<string, string>) => {
    const clean = isDir ? `/s/${encodeURIComponent(token)}/dl${encPath(p)}` : `/s/${encodeURIComponent(token)}/dl`;
    if (!params) return clean;
    const qs = new URLSearchParams(params).toString();
    return qs ? `${clean}?${qs}` : clean;
  };

  const load = async (targetSub = '/') => {
    setLoading(true);
    setErr('');
    try {
      const d = await api.shareList(token, targetSub);
      setNeedsPass(false);
      setIsDir(d.is_dir);
      setName(d.name);
      setNote(d.note);
      setAllowUpload(d.allow_upload);
      if (d.is_dir) {
        setSub(d.sub || '/');
        setEntries(d.entries || []);
      } else {
        setSize(d.size || 0);
        setCategory((d.category as FileEntry['category']) || 'file');
      }
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        setNeedsPass(true);
      } else {
        setErr((e as Error).message);
      }
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void load('/'); }, [token]);

  const unlock = async (ev: Event) => {
    ev.preventDefault();
    try {
      await api.shareAuth(token, password);
      void load('/');
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  const uploadToShare = async (files: FileList | null) => {
    if (!files || !files.length) return;
    for (const f of Array.from(files)) {
      const target = joinPath(sub, f.name);
      try {
        const res = await fetch(`/s/${encodeURIComponent(token)}/up${encPath(target)}`, {
          method: 'PUT',
          body: f,
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        notify(`Uploaded ${f.name}`, 'success');
      } catch (e) {
        notify(`Upload failed: ${(e as Error).message}`, 'error');
      }
    }
    void load(sub);
  };

  if (needsPass) {
    return (
      <div class="center-screen">
        <div class="auth-card">
          <div class="brand-row"><span class="brand-mark"><IconFolder size={17} /></span> Protected Share</div>
          <p class="auth-sub">Enter the password to view this shared file or folder.</p>
          {err && <div class="err-banner">{err}</div>}
          <form onSubmit={unlock}>
            <div class="field">
              <label>Password</label>
              <input class="input" type="password" value={password} autoFocus onInput={(ev) => setPassword((ev.currentTarget as HTMLInputElement).value)} />
            </div>
            <button class="btn btn-primary btn-block" type="submit">Unlock</button>
          </form>
        </div>
      </div>
    );
  }

  if (loading) return <div class="center-screen"><div style={{ color: 'var(--text2)' }}>Loading share...</div></div>;
  if (err) return <div class="center-screen"><div class="auth-card"><div class="err-banner">{err}</div></div></div>;

  if (!isDir) {
    const entry: FileEntry = { name, path: '/' + name, type: 'file', category, size, modified: 0 };
    return (
      <div class="center-screen">
        <div class="auth-card" style={{ maxWidth: 460 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: 14 }}>
            <CategoryIcon category={category} size={30} />
            <div style={{ minWidth: 0 }}>
              <div style={{ fontWeight: 650, wordBreak: 'break-word' }}>{name}</div>
              <div class="mono" style={{ fontSize: 12, color: 'var(--text2)' }}>{humanSize(size)}</div>
            </div>
          </div>
          {note && <p style={{ fontSize: 13, color: 'var(--text2)', marginBottom: 18 }}>{note}</p>}
          <div style={{ display: 'flex', gap: 8 }}>
            <a class="btn btn-primary" style={{ flex: 1 }} href={shareURLFor('/')} download={name}>
              <IconDownload size={16} /> Download
            </a>
            {['image', 'video', 'audio', 'pdf', 'text'].includes(category) && (
              <button class="btn btn-outline" onClick={() => setViewer(entry)}>Preview</button>
            )}
          </div>
        </div>
        {viewer && (
          <MediaViewer
            entry={viewer}
            siblings={[viewer]}
            isAdmin={false}
            urlFor={shareURLFor}
            onNavigate={setViewer}
            onCopyLink={() => { navigator.clipboard?.writeText(window.location.href); notify('Link copied', 'success'); }}
            onClose={() => setViewer(null)}
            notify={notify}
          />
        )}
      </div>
    );
  }

  return (
    <div class="shell">
      <header class="topbar">
        <div class="brand-row"><span class="brand-mark"><IconFolder size={16} /></span> {name}</div>
        <div style={{ flex: 1 }} />
        {allowUpload && (
          <label class="btn btn-primary btn-sm" style={{ cursor: 'pointer' }}>
            <IconUpload size={14} /> Upload
            <input type="file" multiple hidden onChange={(ev) => uploadToShare((ev.currentTarget as HTMLInputElement).files)} />
          </label>
        )}
        <a class="btn btn-outline btn-sm" href={`/s/${encodeURIComponent(token)}/dl`} download={`${name}.zip`}>
          <IconDownload size={14} /> Download ZIP
        </a>
      </header>
      <div class="scroller">
        {note && <div class="panel-card" style={{ padding: 12, fontSize: 13, color: 'var(--text2)' }}>{note}</div>}
        {sub !== '/' && (
          <button class="btn btn-ghost btn-sm" style={{ marginBottom: 10 }} onClick={() => load(sub.replace(/\/[^/]+$/, '') || '/')}>
            ← Back
          </button>
        )}
        <FileList
          entries={entries}
          view="list"
          sortKey="name"
          sortAsc={true}
          onSort={() => {}}
          selected={new Set()}
          onToggleSelect={() => {}}
          onToggleAll={() => {}}
          isAdmin={false}
          baseFileURL={shareURLFor}
          onOpen={(e) => {
            if (e.type === 'dir') void load(e.path);
            else if (['image', 'video', 'audio', 'pdf', 'text'].includes(e.category)) setViewer(e);
            else window.location.href = shareURLFor(e.path);
          }}
          onDownload={(e) => { window.location.href = shareURLFor(e.path); }}
          onCopyLink={(e) => {
            navigator.clipboard?.writeText(window.location.origin + shareURLFor(e.path));
            notify('Link copied', 'success');
          }}
        />
      </div>
      {viewer && (
        <MediaViewer
          entry={viewer}
          siblings={entries}
          isAdmin={false}
          urlFor={shareURLFor}
          onNavigate={setViewer}
          onCopyLink={(e) => { navigator.clipboard?.writeText(window.location.origin + shareURLFor(e.path)); notify('Link copied', 'success'); }}
          onClose={() => setViewer(null)}
          notify={notify}
        />
      )}
    </div>
  );
}
