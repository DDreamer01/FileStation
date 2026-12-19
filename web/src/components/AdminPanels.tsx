import { useEffect, useState } from 'preact/hooks';
import { api } from '../api';
import type { APIToken, AuditEvent, AuthStatus, Share } from '../types';
import { IconCopy, IconTrash } from '../icons';
import { copyToClipboard, formatFullDate } from '../utils';

type Notify = (msg: string, kind?: 'info' | 'success' | 'error') => void;

export function SharesPanel({ baseURL, notify }: { baseURL: string; notify: Notify }) {
  const [shares, setShares] = useState<Share[]>([]);
  const [loading, setLoading] = useState(true);

  const load = async () => {
    setLoading(true);
    try {
      const d = await api.listShares();
      setShares(d.shares);
    } catch (e) {
      notify((e as Error).message, 'error');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void load(); }, []);

  const origin = baseURL || window.location.origin;

  return (
    <div class="panel-max">
      <div class="panel-head">
        <h2>Shared Links</h2>
        <button class="btn btn-outline btn-sm" onClick={load}>Refresh</button>
      </div>
      <div class="panel-card" style={{ padding: 0, overflow: 'hidden' }}>
        {loading ? (
          <div style={{ padding: 24, color: 'var(--text2)' }}>Loading shares...</div>
        ) : shares.length === 0 ? (
          <div style={{ padding: 24, color: 'var(--text2)' }}>
            No active share links. Click the share icon on any file or folder to create an expiring link.
          </div>
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table class="panel-table">
              <thead>
                <tr>
                  <th>Path</th>
                  <th>Flags</th>
                  <th>Downloads</th>
                  <th>Expires</th>
                  <th style={{ width: 90 }} />
                </tr>
              </thead>
              <tbody>
                {shares.map((s) => {
                  const url = `${origin}/s/${s.token}`;
                  return (
                    <tr key={s.id}>
                      <td>
                        <div class="mono" style={{ fontSize: 12.5 }}>{s.path}</div>
                        {s.note && <div style={{ fontSize: 12, color: 'var(--text2)' }}>{s.note}</div>}
                      </td>
                      <td style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                        {s.is_dir && <span class="badge">folder</span>}
                        {s.has_password && <span class="badge badge-warn">password</span>}
                        {s.allow_upload && <span class="badge badge-ok">upload</span>}
                      </td>
                      <td class="mono">{s.downloads}{s.max_downloads > 0 ? ` / ${s.max_downloads}` : ''}</td>
                      <td style={{ fontSize: 12, color: 'var(--text2)' }}>
                        {s.expires_at ? formatFullDate(s.expires_at) : 'Never'}
                      </td>
                      <td>
                        <div style={{ display: 'flex', gap: 4, justifyContent: 'flex-end' }}>
                          <button class="btn-icon" title="Copy URL" onClick={async () => { if (await copyToClipboard(url)) notify('Share URL copied', 'success'); }}>
                            <IconCopy size={15} />
                          </button>
                          <button
                            class="btn-icon"
                            title="Revoke"
                            style={{ color: 'var(--danger)' }}
                            onClick={async () => {
                              await api.deleteShare(s.id);
                              notify('Share revoked', 'success');
                              void load();
                            }}
                          >
                            <IconTrash size={15} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}

export function TokensPanel({ baseURL, notify }: { baseURL: string; notify: Notify }) {
  const [tokens, setTokens] = useState<APIToken[]>([]);
  const [name, setName] = useState('');
  const [scope, setScope] = useState('/');
  const [canRead, setCanRead] = useState(true);
  const [canWrite, setCanWrite] = useState(true);
  const [canDelete, setCanDelete] = useState(false);
  const [days, setDays] = useState('90');
  const [rawToken, setRawToken] = useState('');

  const load = async () => {
    try {
      const d = await api.listTokens();
      setTokens(d.tokens);
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  useEffect(() => { void load(); }, []);

  const create = async (ev: Event) => {
    ev.preventDefault();
    if (!name.trim()) return;
    try {
      const d = await api.createToken({
        name: name.trim(),
        scope_path: scope.trim() || '/',
        can_read: canRead,
        can_write: canWrite,
        can_delete: canDelete,
        expires_days: parseInt(days, 10) || 0,
      });
      setRawToken(d.raw_token);
      setName('');
      notify('Token created (copy it now)', 'success');
      void load();
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  const origin = baseURL || window.location.origin;

  return (
    <div class="panel-max">
      <div class="panel-head">
        <h2>API Tokens</h2>
      </div>
      <div class="panel-card">
        <div style={{ fontSize: 13, color: 'var(--text2)', marginBottom: 14 }}>
          Create scoped Bearer tokens for scripts, CI pipelines, or AI agents — no need to share your admin password.
        </div>
        <form onSubmit={create} style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 10, alignItems: 'end' }}>
          <div class="field" style={{ margin: 0 }}>
            <label>Name</label>
            <input class="input" value={name} placeholder="e.g. agent-exports" onInput={(ev) => setName((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <div class="field" style={{ margin: 0 }}>
            <label>Scope prefix</label>
            <input class="input mono" value={scope} placeholder="/" onInput={(ev) => setScope((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <div class="field" style={{ margin: 0 }}>
            <label>Expires (days, 0=never)</label>
            <input class="input" type="number" min="0" value={days} onInput={(ev) => setDays((ev.currentTarget as HTMLInputElement).value)} />
          </div>
          <button class="btn btn-primary" type="submit">Create token</button>
        </form>
        <div style={{ display: 'flex', gap: 16, marginTop: 12, fontSize: 13 }}>
          <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
            <input type="checkbox" class="checkbox" checked={canRead} onChange={(ev) => setCanRead((ev.currentTarget as HTMLInputElement).checked)} /> Read
          </label>
          <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
            <input type="checkbox" class="checkbox" checked={canWrite} onChange={(ev) => setCanWrite((ev.currentTarget as HTMLInputElement).checked)} /> Write / Upload
          </label>
          <label style={{ display: 'flex', alignItems: 'center', gap: 6, cursor: 'pointer' }}>
            <input type="checkbox" class="checkbox" checked={canDelete} onChange={(ev) => setCanDelete((ev.currentTarget as HTMLInputElement).checked)} /> Delete
          </label>
        </div>

        {rawToken && (
          <div style={{ marginTop: 16 }}>
            <div style={{ fontSize: 12, fontWeight: 600, color: 'var(--warn)', marginBottom: 6 }}>
              Shown once — copy your token now:
            </div>
            <div class="code-box" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
              <span>{rawToken}</span>
              <button class="btn btn-outline btn-sm" onClick={async () => { if (await copyToClipboard(rawToken)) notify('Copied', 'success'); }}>Copy</button>
            </div>
            <div style={{ fontSize: 12, color: 'var(--text2)', margin: '10px 0 6px' }}>Example curl upload:</div>
            <div class="code-box">{`curl -H "Authorization: Bearer ${rawToken}" -T output.mp4 "${origin}/files${scope === '/' ? '' : scope}/output.mp4"`}</div>
          </div>
        )}
      </div>

      <div class="panel-card" style={{ padding: 0, overflow: 'hidden' }}>
        {tokens.length === 0 ? (
          <div style={{ padding: 24, color: 'var(--text2)' }}>No API tokens yet.</div>
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table class="panel-table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Token</th>
                  <th>Scope</th>
                  <th>Permissions</th>
                  <th>Last used</th>
                  <th style={{ width: 50 }} />
                </tr>
              </thead>
              <tbody>
                {tokens.map((t) => (
                  <tr key={t.id}>
                    <td style={{ fontWeight: 500 }}>{t.name}</td>
                    <td class="mono" style={{ fontSize: 12 }}>{t.prefix_hint}</td>
                    <td class="mono" style={{ fontSize: 12 }}>{t.scope_path}</td>
                    <td style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
                      {t.can_read && <span class="badge">read</span>}
                      {t.can_write && <span class="badge badge-ok">write</span>}
                      {t.can_delete && <span class="badge badge-warn">delete</span>}
                    </td>
                    <td style={{ fontSize: 12, color: 'var(--text2)' }}>
                      {t.last_used_at ? formatFullDate(t.last_used_at) : 'Never'}
                    </td>
                    <td>
                      <button
                        class="btn-icon"
                        style={{ color: 'var(--danger)' }}
                        title="Revoke"
                        onClick={async () => {
                          await api.deleteToken(t.id);
                          notify('Token revoked', 'success');
                          void load();
                        }}
                      >
                        <IconTrash size={15} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}

export function SettingsPanel({ status, notify }: { status: AuthStatus; notify: Notify }) {
  const [cur, setCur] = useState('');
  const [next, setNext] = useState('');
  const [events, setEvents] = useState<AuditEvent[]>([]);

  useEffect(() => {
    api.listAudit().then((d) => setEvents(d.events)).catch(() => {});
  }, []);

  const changePass = async (ev: Event) => {
    ev.preventDefault();
    try {
      await api.changePassword(cur, next);
      setCur('');
      setNext('');
      notify('Password updated (other sessions signed out)', 'success');
    } catch (e) {
      notify((e as Error).message, 'error');
    }
  };

  return (
    <div class="panel-max">
      <div class="panel-head"><h2>Settings &amp; Security</h2></div>
      <div class="panel-card">
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: 12, fontSize: 13 }}>
          <div><div style={{ color: 'var(--text3)', fontSize: 11, textTransform: 'uppercase' }}>Signed in as</div><div class="mono">{status.actor}</div></div>
          <div><div style={{ color: 'var(--text3)', fontSize: 11, textTransform: 'uppercase' }}>Public read mode</div><div>{status.public_read ? 'Enabled' : 'Disabled'}</div></div>
          <div><div style={{ color: 'var(--text3)', fontSize: 11, textTransform: 'uppercase' }}>Dotfiles</div><div>{status.allow_dotfiles ? 'Allowed' : 'Blocked (recommended)'}</div></div>
          <div><div style={{ color: 'var(--text3)', fontSize: 11, textTransform: 'uppercase' }}>Video thumbs (ffmpeg)</div><div>{status.has_ffmpeg ? 'Available' : 'Not installed'}</div></div>
        </div>
      </div>

      <div class="panel-card">
        <h3 style={{ fontSize: 15, marginBottom: 12 }}>Change Password</h3>
        <form onSubmit={changePass} style={{ maxWidth: 360 }}>
          <div class="field"><label>Current password</label><input class="input" type="password" value={cur} onInput={(ev) => setCur((ev.currentTarget as HTMLInputElement).value)} /></div>
          <div class="field"><label>New password</label><input class="input" type="password" value={next} onInput={(ev) => setNext((ev.currentTarget as HTMLInputElement).value)} /></div>
          <button class="btn btn-primary" type="submit" disabled={!cur || next.length < 6}>Update password</button>
        </form>
      </div>

      <div class="panel-card" style={{ padding: 0, overflow: 'hidden' }}>
        <div style={{ padding: '14px 18px', borderBottom: '1px solid var(--border)', fontWeight: 600, fontSize: 14 }}>Recent Audit Events</div>
        <div style={{ overflowX: 'auto' }}>
          <table class="panel-table">
            <thead><tr><th>When</th><th>Actor</th><th>Action</th><th>Path</th><th>IP</th></tr></thead>
            <tbody>
              {events.map((a) => (
                <tr key={a.id}>
                  <td style={{ fontSize: 12, color: 'var(--text2)', whiteSpace: 'nowrap' }}>{formatFullDate(a.created_at)}</td>
                  <td class="mono" style={{ fontSize: 12 }}>{a.actor}</td>
                  <td><span class="badge">{a.action}</span></td>
                  <td class="mono" style={{ fontSize: 12 }}>{a.path}</td>
                  <td class="mono" style={{ fontSize: 12, color: 'var(--text2)' }}>{a.ip}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
