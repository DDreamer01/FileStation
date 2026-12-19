import { useState } from 'preact/hooks';
import type { Category, FileEntry } from '../types';
import {
  IconArchive, IconAudio, IconDownload, IconEdit, IconFile, IconFolder,
  IconImage, IconLink, IconMove, IconPlay, IconShare, IconTrash, IconVideo,
} from '../icons';
import { fileURL, humanDate, humanSize, isEditable } from '../utils';

export function CategoryIcon({ category, size = 18 }: { category: Category; size?: number }) {
  const cls = `cat-icon ${category}`;
  switch (category) {
    case 'dir': return <span class={cls}><IconFolder size={size} /></span>;
    case 'video': return <span class={cls}><IconVideo size={size} /></span>;
    case 'image': return <span class={cls}><IconImage size={size} /></span>;
    case 'audio': return <span class={cls}><IconAudio size={size} /></span>;
    case 'archive': return <span class={cls}><IconArchive size={size} /></span>;
    default: return <span class={cls}><IconFile size={size} /></span>;
  }
}

interface FileListProps {
  entries: FileEntry[];
  view: 'list' | 'grid';
  sortKey: 'name' | 'size' | 'modified';
  sortAsc: boolean;
  onSort: (k: 'name' | 'size' | 'modified') => void;
  selected: Set<string>;
  onToggleSelect: (p: string) => void;
  onToggleAll: (checked: boolean) => void;
  isAdmin: boolean;
  baseFileURL?: (path: string, params?: Record<string, string>) => string;
  onOpen: (e: FileEntry) => void;
  onDownload: (e: FileEntry) => void;
  onCopyLink: (e: FileEntry) => void;
  onRename?: (e: FileEntry) => void;
  onMove?: (e: FileEntry) => void;
  onDelete?: (e: FileEntry) => void;
  onShare?: (e: FileEntry) => void;
  onEdit?: (e: FileEntry) => void;
  onDropMove?: (srcPath: string, targetDir: string) => void;
  onDropExternal?: (dt: DataTransfer, targetDir: string) => void;
}

export function FileList(props: FileListProps) {
  const { entries, view, selected, isAdmin } = props;
  const [dragTarget, setDragTarget] = useState<string | null>(null);
  const urlFor = props.baseFileURL || fileURL;

  const allSelected = entries.length > 0 && entries.every((e) => selected.has(e.path));

  const dragHandlers = (e: FileEntry) => {
    if (!isAdmin) return {};
    return {
      draggable: true,
      onDragStart: (ev: DragEvent) => {
        ev.dataTransfer?.setData('application/x-fs-path', e.path);
        if (ev.dataTransfer) ev.dataTransfer.effectAllowed = 'move';
      },
      onDragOver: (ev: DragEvent) => {
        if (e.type !== 'dir') return;
        ev.preventDefault();
        setDragTarget(e.path);
      },
      onDragLeave: () => {
        if (dragTarget === e.path) setDragTarget(null);
      },
      onDrop: (ev: DragEvent) => {
        if (e.type !== 'dir') return;
        ev.preventDefault();
        ev.stopPropagation();
        setDragTarget(null);
        const internal = ev.dataTransfer?.getData('application/x-fs-path');
        if (internal && internal !== e.path) {
          props.onDropMove?.(internal, e.path);
        } else if (ev.dataTransfer && props.onDropExternal) {
          props.onDropExternal(ev.dataTransfer, e.path);
        }
      },
    };
  };

  if (entries.length === 0) {
    return (
      <div class="empty-state">
        <IconFolder size={40} />
        <div class="empty-title">Nothing here yet</div>
        <div>{isAdmin ? 'Drop files or folders here, or click Upload.' : 'This folder is empty.'}</div>
      </div>
    );
  }

  if (view === 'grid') {
    return (
      <div class="file-grid">
        {entries.map((e) => {
          const isSel = selected.has(e.path);
          const isDrop = dragTarget === e.path;
          const isMediaThumb = e.category === 'image' || e.category === 'video';
          const thumbSrc = isMediaThumb && e.ext !== '.svg' && e.ext !== '.ico'
            ? urlFor(e.path, { thumb: 'sm' })
            : e.ext === '.svg' ? urlFor(e.path, { preview: '1' }) : '';

          return (
            <div
              key={e.path}
              class={`grid-card${isSel ? ' selected' : ''}${isDrop ? ' drop-target' : ''}`}
              onClick={() => props.onOpen(e)}
              {...dragHandlers(e)}
            >
              <input
                type="checkbox"
                class="card-check"
                checked={isSel}
                onClick={(ev) => ev.stopPropagation()}
                onChange={() => props.onToggleSelect(e.path)}
                aria-label={`Select ${e.name}`}
              />
              <div class="thumb-box">
                {thumbSrc ? (
                  <img
                    src={thumbSrc}
                    alt={e.name}
                    loading="lazy"
                    onError={(ev) => { (ev.currentTarget as HTMLImageElement).style.display = 'none'; }}
                  />
                ) : (
                  <CategoryIcon category={e.category} size={38} />
                )}
                {e.category === 'video' && (
                  <span class="thumb-badge"><IconPlay size={10} /> VIDEO</span>
                )}
              </div>
              <div class="card-info">
                <div class="card-title" title={e.name}>{e.name}</div>
                <div class="card-meta">
                  {e.type === 'dir' ? `${e.children ?? 0} items` : humanSize(e.size)}
                </div>
              </div>
              {isAdmin && props.onShare && (
                <button
                  class="card-menu"
                  title="Share"
                  onClick={(ev) => { ev.stopPropagation(); props.onShare?.(e); }}
                >
                  <IconShare size={13} />
                </button>
              )}
            </div>
          );
        })}
      </div>
    );
  }

  const sortArrow = (k: 'name' | 'size' | 'modified') =>
    props.sortKey === k ? (props.sortAsc ? ' ↑' : ' ↓') : '';

  return (
    <table class="file-table">
      <thead>
        <tr>
          <th style={{ width: '34px' }}>
            <input
              type="checkbox"
              class="checkbox"
              checked={allSelected}
              onChange={(ev) => props.onToggleAll((ev.currentTarget as HTMLInputElement).checked)}
              aria-label="Select all"
            />
          </th>
          <th class="sortable" onClick={() => props.onSort('name')}>Name{sortArrow('name')}</th>
          <th class="sortable" style={{ width: '110px' }} onClick={() => props.onSort('size')}>Size{sortArrow('size')}</th>
          <th class="sortable col-date" style={{ width: '130px' }} onClick={() => props.onSort('modified')}>Modified{sortArrow('modified')}</th>
          <th style={{ width: '190px' }} />
        </tr>
      </thead>
      <tbody>
        {entries.map((e) => {
          const isSel = selected.has(e.path);
          const isDrop = dragTarget === e.path;
          return (
            <tr
              key={e.path}
              class={`file-row${isSel ? ' selected' : ''}${isDrop ? ' drop-target' : ''}`}
              onClick={() => props.onOpen(e)}
              {...dragHandlers(e)}
            >
              <td onClick={(ev) => ev.stopPropagation()}>
                <input
                  type="checkbox"
                  class="checkbox"
                  checked={isSel}
                  onChange={() => props.onToggleSelect(e.path)}
                  aria-label={`Select ${e.name}`}
                />
              </td>
              <td>
                <div class="name-cell">
                  <CategoryIcon category={e.category} size={18} />
                  <span class="entry-name" title={e.name}>{e.name}</span>
                </div>
              </td>
              <td class="meta-cell">{e.type === 'dir' ? `${e.children ?? 0} items` : humanSize(e.size)}</td>
              <td class="meta-cell col-date">{humanDate(e.modified)}</td>
              <td onClick={(ev) => ev.stopPropagation()}>
                <div class="row-actions">
                  {e.type === 'file' && isAdmin && isEditable(e.category) && props.onEdit && (
                    <button class="btn-icon" title="Edit" onClick={() => props.onEdit?.(e)}><IconEdit size={15} /></button>
                  )}
                  {isAdmin && props.onShare && (
                    <button class="btn-icon" title="Share link" onClick={() => props.onShare?.(e)}><IconShare size={15} /></button>
                  )}
                  <button class="btn-icon" title="Copy link" onClick={() => props.onCopyLink(e)}><IconLink size={15} /></button>
                  {e.type === 'file' && (
                    <button class="btn-icon" title="Download" onClick={() => props.onDownload(e)}><IconDownload size={15} /></button>
                  )}
                  {isAdmin && props.onMove && (
                    <button class="btn-icon" title="Move" onClick={() => props.onMove?.(e)}><IconMove size={15} /></button>
                  )}
                  {isAdmin && props.onRename && (
                    <button class="btn-icon" title="Rename" onClick={() => props.onRename?.(e)}><IconEdit size={15} /></button>
                  )}
                  {isAdmin && props.onDelete && (
                    <button class="btn-icon" title="Delete" style={{ color: 'var(--danger)' }} onClick={() => props.onDelete?.(e)}>
                      <IconTrash size={15} />
                    </button>
                  )}
                </div>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
