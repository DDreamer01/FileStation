import { useEffect, useRef, useState } from 'preact/hooks';
import type { FileEntry } from '../types';
import {
  IconAudio, IconChevronLeft, IconChevronRight, IconClose, IconDownload,
  IconEdit, IconLink, IconPip, IconZoom,
} from '../icons';
import { fileURL, humanSize, isEditable, isMarkdown, renderSafeMarkdown } from '../utils';

interface MediaViewerProps {
  entry: FileEntry;
  siblings: FileEntry[];
  isAdmin: boolean;
  startInEdit?: boolean;
  urlFor?: (path: string, params?: Record<string, string>) => string;
  onNavigate: (entry: FileEntry) => void;
  onCopyLink: (entry: FileEntry) => void;
  onSaved?: () => void;
  onClose: () => void;
  notify: (msg: string, kind?: 'info' | 'success' | 'error') => void;
}

export function MediaViewer({
  entry,
  siblings,
  isAdmin,
  startInEdit = false,
  urlFor = fileURL,
  onNavigate,
  onCopyLink,
  onSaved,
  onClose,
  notify,
}: MediaViewerProps) {
  const [zoomed, setZoomed] = useState(false);
  const [speed, setSpeed] = useState('1');
  const [textContent, setTextContent] = useState<string>('');
  const [truncated, setTruncated] = useState(false);
  const [loadingText, setLoadingText] = useState(false);
  const [editing, setEditing] = useState(startInEdit);
  const [saving, setSaving] = useState(false);
  const videoRef = useRef<HTMLVideoElement>(null);
  const touchStartX = useRef<number | null>(null);

  const mediaSiblings = siblings.filter(
    (s) => s.type === 'file' && (s.category === 'image' || s.category === 'video' || s.category === 'audio')
  );
  const idx = mediaSiblings.findIndex((s) => s.path === entry.path);
  const canNav = idx >= 0 && mediaSiblings.length > 1;

  const go = (delta: number) => {
    if (!canNav) return;
    const next = mediaSiblings[(idx + delta + mediaSiblings.length) % mediaSiblings.length];
    setZoomed(false);
    setEditing(false);
    onNavigate(next);
  };

  useEffect(() => {
    setZoomed(false);
    setEditing(startInEdit);
    if (entry.category === 'text') {
      setLoadingText(true);
      setTruncated(false);
      fetch(urlFor(entry.path, { preview: '1' }), {
        headers: startInEdit ? {} : { Range: 'bytes=0-1048575' },
        credentials: 'same-origin',
      })
        .then(async (r) => {
          setTruncated(r.status === 206);
          setTextContent(await r.text());
        })
        .catch(() => setTextContent('Failed to load file preview.'))
        .finally(() => setLoadingText(false));
    }
  }, [entry.path, startInEdit]);

  useEffect(() => {
    if (videoRef.current) videoRef.current.playbackRate = parseFloat(speed);
  }, [speed, entry.path]);

  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      if (editing) {
        if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 's') {
          ev.preventDefault();
          void handleSave();
        }
        return;
      }
      if (ev.key === 'Escape') onClose();
      else if (ev.key === 'ArrowLeft' && entry.category !== 'video') go(-1);
      else if (ev.key === 'ArrowRight' && entry.category !== 'video') go(1);
      else if (ev.key === '[') go(-1);
      else if (ev.key === ']') go(1);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const handleSave = async () => {
    setSaving(true);
    try {
      const res = await fetch(fileURL(entry.path), {
        method: 'PUT',
        credentials: 'same-origin',
        body: new TextEncoder().encode(textContent),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      notify('Saved', 'success');
      setEditing(false);
      onSaved?.();
    } catch (e) {
      notify(`Save failed: ${(e as Error).message}`, 'error');
    } finally {
      setSaving(false);
    }
  };

  const togglePip = () => {
    const v = videoRef.current;
    if (!v) return;
    if (document.pictureInPictureElement) void document.exitPictureInPicture();
    else if (v.requestPictureInPicture) void v.requestPictureInPicture().catch(() => {});
  };

  const downloadURL = urlFor(entry.path);
  const previewURL = urlFor(entry.path, { preview: '1' });

  return (
    <div class="lightbox">
      <div class="lb-bar">
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
          <span class="lb-title" title={entry.name}>{entry.name}</span>
          <span class="lb-meta">
            {humanSize(entry.size)}
            {canNav ? ` · ${idx + 1}/${mediaSiblings.length}` : ''}
          </span>
        </div>
        <div class="lb-actions">
          {entry.category === 'video' && (
            <>
              <select class="lb-select" value={speed} onChange={(ev) => setSpeed((ev.currentTarget as HTMLSelectElement).value)}>
                <option value="0.5">0.5×</option>
                <option value="0.75">0.75×</option>
                <option value="1">1×</option>
                <option value="1.25">1.25×</option>
                <option value="1.5">1.5×</option>
                <option value="2">2×</option>
              </select>
              <button class="lb-btn" title="Picture in Picture" onClick={togglePip}><IconPip size={17} /></button>
            </>
          )}
          {entry.category === 'image' && (
            <button class="lb-btn" title="Zoom" onClick={() => setZoomed((z) => !z)}><IconZoom size={17} /></button>
          )}
          {canNav && (
            <>
              <button class="lb-btn" title="Previous ([)" onClick={() => go(-1)}><IconChevronLeft size={18} /></button>
              <button class="lb-btn" title="Next (])" onClick={() => go(1)}><IconChevronRight size={18} /></button>
            </>
          )}
          {isAdmin && isEditable(entry.category) && !editing && (
            <button class="lb-btn" title="Edit" onClick={() => setEditing(true)}><IconEdit size={16} /></button>
          )}
          <button class="lb-btn" title="Copy link" onClick={() => onCopyLink(entry)}><IconLink size={16} /></button>
          <a class="lb-btn" href={downloadURL} download={entry.name} title="Download"><IconDownload size={16} /></a>
          <button class="lb-btn" title="Close (Esc)" onClick={onClose}><IconClose size={18} /></button>
        </div>
      </div>

      <div
        class={`lb-stage${zoomed ? ' zoomed' : ''}`}
        onClick={(ev) => {
          if (ev.target === ev.currentTarget && !editing) onClose();
        }}
        onTouchStart={(ev) => { touchStartX.current = ev.touches[0].clientX; }}
        onTouchEnd={(ev) => {
          if (touchStartX.current === null || !canNav) return;
          const dx = ev.changedTouches[0].clientX - touchStartX.current;
          touchStartX.current = null;
          if (Math.abs(dx) > 65 && !zoomed) go(dx < 0 ? 1 : -1);
        }}
      >
        {entry.category === 'video' && (
          <video ref={videoRef} src={previewURL} controls autoPlay playsInline preload="metadata" />
        )}

        {entry.category === 'image' && (
          <img
            src={previewURL}
            alt={entry.name}
            class={zoomed ? 'zoomed' : ''}
            style={{ cursor: zoomed ? 'zoom-out' : 'zoom-in' }}
            onClick={() => setZoomed((z) => !z)}
          />
        )}

        {entry.category === 'audio' && (
          <div class="audio-box">
            <div class="brand-mark" style={{ width: 64, height: 64, borderRadius: '50%' }}>
              <IconAudio size={28} />
            </div>
            <div style={{ fontWeight: 600, textAlign: 'center', wordBreak: 'break-word' }}>{entry.name}</div>
            <audio src={previewURL} controls autoPlay preload="metadata" onEnded={() => go(1)} />
          </div>
        )}

        {entry.category === 'pdf' && <iframe src={previewURL} title={entry.name} />}

        {entry.category === 'text' && editing && (
          <div class="lb-editor">
            <textarea value={textContent} onInput={(ev) => setTextContent((ev.currentTarget as HTMLTextAreaElement).value)} spellcheck={false} />
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <span style={{ color: 'rgba(255,255,255,0.5)', fontSize: 12 }}>Ctrl+S to save · {textContent.length} chars</span>
              <div style={{ display: 'flex', gap: 8 }}>
                <button class="btn btn-outline" onClick={() => setEditing(false)}>Cancel</button>
                <button class="btn btn-primary" disabled={saving} onClick={handleSave}>{saving ? 'Saving...' : 'Save'}</button>
              </div>
            </div>
          </div>
        )}

        {entry.category === 'text' && !editing && (
          <div class="lb-doc">
            {loadingText ? (
              <div style={{ color: 'var(--text2)' }}>Loading preview...</div>
            ) : isMarkdown(entry.name) ? (
              <div class="md" dangerouslySetInnerHTML={{ __html: renderSafeMarkdown(textContent) }} />
            ) : (
              <pre>{textContent}</pre>
            )}
            {truncated && (
              <div style={{ marginTop: 14, fontSize: 12, color: 'var(--text3)' }}>
                Preview truncated at 1 MB. Download the file for the full contents.
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
