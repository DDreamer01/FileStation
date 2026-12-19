import type { Category } from './types';

export function encPath(p: string): string {
  const clean = p.startsWith('/') ? p : '/' + p;
  return clean
    .split('/')
    .map((seg, i) => (i === 0 ? '' : encodeURIComponent(seg)))
    .join('/');
}

export function fileURL(p: string, params?: Record<string, string>): string {
  const base = '/files' + encPath(p);
  if (!params) return base;
  const qs = new URLSearchParams(params).toString();
  return qs ? `${base}?${qs}` : base;
}

export function joinPath(base: string, child: string): string {
  const raw = `${base}/${child}`.replace(/\/+/g, '/');
  return raw.startsWith('/') ? raw : '/' + raw;
}

export function parentDir(p: string): string {
  const clean = p.replace(/\/+$/, '');
  const idx = clean.lastIndexOf('/');
  return idx <= 0 ? '/' : clean.slice(0, idx);
}

export function humanSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let n = bytes;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return i === 0 ? `${n} B` : `${n.toFixed(1)} ${units[i]}`;
}

export function humanDate(unixSec: number): string {
  if (!unixSec) return '—';
  const d = new Date(unixSec * 1000);
  const diff = (Date.now() - d.getTime()) / 1000;
  if (diff < 60 && diff >= -60) return 'just now';
  if (diff < 3600 && diff > 0) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400 && diff > 0) return `${Math.floor(diff / 3600)}h ago`;
  if (diff < 86400 * 7 && diff > 0) return `${Math.floor(diff / 86400)}d ago`;
  return d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
}

export function formatFullDate(unixSec: number): string {
  if (!unixSec) return '—';
  return new Date(unixSec * 1000).toLocaleString();
}

export function extOf(name: string): string {
  const idx = name.lastIndexOf('.');
  return idx >= 0 ? name.slice(idx).toLowerCase() : '';
}

export function isMarkdown(name: string): boolean {
  const e = extOf(name);
  return e === '.md' || e === '.markdown';
}

export function isEditable(category: Category): boolean {
  return category === 'text';
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fallback below
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

function escapeHTML(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function sanitizeURL(raw: string): string {
  const trimmed = raw.trim();
  if (
    trimmed.startsWith('http://') ||
    trimmed.startsWith('https://') ||
    trimmed.startsWith('mailto:') ||
    trimmed.startsWith('/') ||
    trimmed.startsWith('#') ||
    trimmed.startsWith('./')
  ) {
    return escapeHTML(trimmed);
  }
  return '#';
}

// Safe markdown renderer: escapes all HTML first and allowlists URL schemes (no javascript:/data: injection).
export function renderSafeMarkdown(md: string): string {
  const inline = (s: string): string => {
    let out = escapeHTML(s);
    out = out.replace(/`([^`]+)`/g, '<code>$1</code>');
    out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
    out = out.replace(/(^|[^*])\*([^*]+)\*(?!\*)/g, '$1<em>$2</em>');
    out = out.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_, alt, url) => `<img src="${sanitizeURL(url)}" alt="${alt}" loading="lazy" />`);
    out = out.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_, text, url) => `<a href="${sanitizeURL(url)}" target="_blank" rel="noopener noreferrer">${text}</a>`);
    return out;
  };

  const lines = md.replace(/\r\n?/g, '\n').split('\n');
  let html = '';
  let i = 0;
  let inCode = false;
  let codeBuf: string[] = [];
  let listType: 'ul' | 'ol' | null = null;
  const closeList = () => {
    if (listType) {
      html += `</${listType}>`;
      listType = null;
    }
  };

  while (i < lines.length) {
    const ln = lines[i];
    if (/^```/.test(ln)) {
      closeList();
      if (inCode) {
        html += `<pre><code>${escapeHTML(codeBuf.join('\n'))}</code></pre>`;
        codeBuf = [];
        inCode = false;
      } else {
        inCode = true;
      }
      i++;
      continue;
    }
    if (inCode) {
      codeBuf.push(ln);
      i++;
      continue;
    }
    if (!ln.trim()) {
      closeList();
      i++;
      continue;
    }
    const h = ln.match(/^(#{1,6})\s+(.*)$/);
    if (h) {
      closeList();
      const lvl = h[1].length;
      html += `<h${lvl}>${inline(h[2])}</h${lvl}>`;
      i++;
      continue;
    }
    if (/^(\s*[-*_]\s*){3,}\s*$/.test(ln)) {
      closeList();
      html += '<hr />';
      i++;
      continue;
    }
    if (/^>\s?/.test(ln)) {
      closeList();
      html += `<blockquote>${inline(ln.replace(/^>\s?/, ''))}</blockquote>`;
      i++;
      continue;
    }
    const ul = ln.match(/^\s*[-*+]\s+(.*)$/);
    const ol = ln.match(/^\s*\d+[.)]\s+(.*)$/);
    if (ul || ol) {
      const t = ul ? 'ul' : 'ol';
      if (listType !== t) {
        closeList();
        html += `<${t}>`;
        listType = t;
      }
      html += `<li>${inline(ul ? ul[1] : ol![1])}</li>`;
      i++;
      continue;
    }
    closeList();
    const para: string[] = [ln];
    i++;
    while (
      i < lines.length &&
      lines[i].trim() &&
      !/^#{1,6}\s/.test(lines[i]) &&
      !/^```/.test(lines[i]) &&
      !/^>\s?/.test(lines[i]) &&
      !/^\s*[-*+]\s+/.test(lines[i]) &&
      !/^\s*\d+[.)]\s+/.test(lines[i])
    ) {
      para.push(lines[i]);
      i++;
    }
    html += `<p>${para.map(inline).join('<br />')}</p>`;
  }
  if (inCode) {
    html += `<pre><code>${escapeHTML(codeBuf.join('\n'))}</code></pre>`;
  }
  closeList();
  return html;
}
