import { useEffect, useState } from 'preact/hooks';
import { api } from '../api';
import type { FileEntry } from '../types';
import { IconClose, IconFolder } from '../icons';
import { copyToClipboard, joinPath } from '../utils';

interface ModalShellProps {
  title: string;
  onClose: () => void;
  wide?: boolean;
  children: any;
  footer?: any;
}

export function ModalShell({ title, onClose, wide, children, footer }: ModalShellProps) {
  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => { if (ev.key === 'Escape') onClose(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return (
    <div class="overlay" onClick={(ev) => { if (ev.target === ev.currentTarget) onClose(); }}>
      <div class={`modal${wide ? ' modal-lg' : ''}`}>
        <div class="modal-head">
          <span class="modal-title">{title}</span>
          <button class="btn-icon" onClick={onClose} aria-label="Close"><IconClose size={16} /></button>
        </div>
        <div class="modal-body">{children}</div>
        {footer && <div class="modal-foot">{footer}</div>}
      </div>
    </div>
  );
}

export function TextPromptModal({
  title,
  label,
  initial = '',
  submitLabel,
  placeholder,
  onSubmit,
  onClose,
}: {
  title: string;
  label: string;
  initial?: string;
  submitLabel: string;
  placeholder?: string;
  onSubmit: (val: string) => Promise<void>;
  onClose: () => void;
}) {
  const [val, setVal] = useState(initial);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    const t = val.trim();
    if (!t) return;
    setBusy(true);
    try { await onSubmit(t); onClose(); } finally { setBusy(false); }
  };

  return (
    <ModalShell
      title={title}
      onClose={onClose}
      footer={
        <>
          <button class="btn btn-ghost" onClick={onClose}>Cancel</button>
          <button class="btn btn-primary" disabled={busy || !val.trim()} onClick={submit}>
            {busy ? 'Working...' : submitLabel}
          </button>
        </>
      }
    >
      <div class="field">
        <label>{label}</label>
        <input
          class="input"
          value={val}
          placeholder={placeholder}
          autoFocus
          onInput={(ev) => setVal((ev.currentTarget as HTMLInputElement).value)}
          onKeyDown={(ev) => { if (ev.key === 'Enter') void submit(); }}
        />
      </div>
    </ModalShell>
  );
}

export function MoveModal({
  paths,
  onDone,
  onClose,
  notify,
}: {
  paths: string[];
  onDone: () => void;
  onClose: () => void;
  notify: (m: string, k?: 'info' | 'success' | 'error') => void;
}) {
  const [target, setTarget] = useState('/');
  const [dirs, setDirs] = useState<FileEntry[]>([]);
  const [browsePath, setBrowsePath] = useState('/');
  const [busy, setBusy] = useState(false);

  const load = async (p: string) => {
    setBrowsePath(p);
    setTarget(p);
    try {
      const d = await api.list(p, true);
      setDirs(d.entries);
    } catch {
      setDirs([]);
    }
  };

  useEffect(() => { void load('/'); }, []);

  const submit = async () => {
    setBusy(true);
    let ok = 0;
    let fail = 0;
    for (const src of paths) {
      const name = src.split('/').pop() || src;
      const dst = joinPath(target, name);
      if (dst === src) { fail++; continue; }
      try { await api.move(src, dst); ok++; } catch { fail++; }
    }
    setBusy(false);
    if (ok) notify(`Moved ${ok} item${ok > 1 ? 's' : ''}`, 'success');
    if (fail) notify(`${fail} item${fail > 1 ? 's' : ''} failed`, 'error');
    onDone();
    onClose();
  };

  const parent = browsePath === '/' ? null : browsePath.replace(/\/[^/]+$/, '') || '/';

  return (
    <ModalShell
      title={`Move ${paths.length} item${paths.length > 1 ? 's' : ''}`}
      onClose={onClose}
      footer={
        <>
          <button class="btn btn-ghost" onClick={onClose}>Cancel</button>
          <button class="btn btn-primary" disabled={busy} onClick={submit}>
            Move to {target}
          </button>
        </>
      }
    >
      <div style={{ fontSize: 12, color: 'var(--text2)', marginBottom: 8 }}>
        Destination: <span class="mono">{target}</span>
      </div>
      <div class="tree-box">
        {parent !== null && (
          <div class="tree-row" onClick={() => load(parent)}>
            <IconFolder size={15} /> .. (up)
          </div>
        )}
        <div class={`tree-row${target === browsePath ? ' active' : ''}`} onClick={() => setTarget(browsePath)}>
          <IconFolder size={15} /> Current: {browsePath}
        </div>
        {dirs.map((d) => (
          <div
            key={d.path}
            class={`tree-row${target === d.path ? ' active' : ''}`}
            onClick={() => setTarget(d.path)}
            onDblClick={() => load(d.path)}
          >
            <IconFolder size={15} />
            <span style={{ flex: 1 }}>{d.name}</span>
            <button class="btn btn-ghost btn-sm" onClick={(ev) => { ev.stopPropagation(); void load(d.path); }}>Open</button>
          </div>
        ))}
      </div>
    </ModalShell>
  );
}

export function ShareModal({
  entry,
  onClose,
  notify,
}: {
  entry: FileEntry;
  onClose: () => void;
  notify: (m: string, k?: 'info' | 'success' | 'error') => void;
}) {
  const [password, setPassword] = useState('');
  const [expiresHours, setExpiresHours] = useState('168');
  const [maxDownloads, setMaxDownloads] = useState('0');
  const [allowUpload, setAllowUpload] = useState(false);
  const [note, setNote] = useState('');
  const [resultURL, setResultURL] = useState('');
  const [busy, setBusy] = useState(false);

  const create = async () => {
    setBusy(true);
    try {
      const res = await api.createShare({
        path: entry.path,
        password: password || undefined,
        expires_hours: parseInt(expiresHours, 10) || 0,
        max_downloads: parseInt(maxDownloads, 10) || 0,
        allow_upload: entry.type === 'dir' && allowUpload,
        note,
      });
      setResultURL(res.url);
      if (await copyToClipboard(res.url)) notify('Share link copied', 'success');
    } catch (e) {
      notify((e as Error).message, 'error');
    } finally {
      setBusy(false);
    }
  };

  return (
    <ModalShell
      title={`Share: ${entry.name}`}
      onClose={onClose}
      footer={
        resultURL ? (
          <>
            <button class="btn btn-outline" onClick={async () => { if (await copyToClipboard(resultURL)) notify('Copied', 'success'); }}>Copy link</button>
            <button class="btn btn-primary" onClick={onClose}>Done</button>
          </>
        ) : (
          <>
            <button class="btn btn-ghost" onClick={onClose}>Cancel</button>
            <button class="btn btn-primary" disabled={busy} onClick={create}>{busy ? 'Creating...' : 'Create share link'}</button>
          </>
        )
      }
    >
      {resultURL ? (
        <div>
          <div style={{ fontSize: 13, color: 'var(--text2)', marginBottom: 8 }}>
            Anyone with this link can access <span class="mono">{entry.path}</span>:
          </div>
          <div class="code-box">{resultURL}</div>
        </div>
      ) : (
        <>
          <div class="field">
            <label>Expires after</label>
            <select class="select" value={expiresHours} onChange={(ev) => setExpiresHours((ev.currentTarget as HTMLSelectElement).value)}>
              <option value="1">1 hour</option>
              <option value="24">24 hours</option>
              <option value="168">7 days</option>
              <option value="720">30 days</option>
              <option value="0">Never</option>
            </select>
          </div>
          <div class="field">
            <label>Optional password</label>
            <input class="input" type="password" value={password} placeholder="Leave blank for no password" onInput={(ev) => setPassword((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <div class="field">
            <label>Max downloads (0 = unlimited)</label>
            <input class="input" type="number" min="0" value={maxDownloads} onInput={(ev) => setMaxDownloads((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <div class="field">
            <label>Note (optional)</label>
            <input class="input" value={note} placeholder="e.g. Render deliverable v3" onInput={(ev) => setNote((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          {entry.type === 'dir' && (
            <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
              <input type="checkbox" class="checkbox" checked={allowUpload} onChange={(ev) => setAllowUpload((ev.currentTarget as HTMLInputElement).checked)} />
              Allow visitors to upload files into this folder
            </label>
          )}
        </>
      )}
    </ModalShell>
  );
}
