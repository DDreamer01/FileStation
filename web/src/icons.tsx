interface IconProps {
  size?: number;
  className?: string;
}

const p = (size = 16, className = '') => ({
  width: size,
  height: size,
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  'stroke-width': 1.85,
  'stroke-linecap': 'round' as const,
  'stroke-linejoin': 'round' as const,
  class: className || undefined,
});

export const IconFolder = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" /></svg>
);
export const IconFile = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" /><polyline points="14 2 14 8 20 8" /></svg>
);
export const IconVideo = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><rect x="2" y="5" width="15" height="14" rx="2" /><polygon points="22 7 17 12 22 17 22 7" /></svg>
);
export const IconImage = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><rect x="3" y="3" width="18" height="18" rx="2" /><circle cx="8.5" cy="8.5" r="1.5" /><polyline points="21 15 16 10 5 21" /></svg>
);
export const IconAudio = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M9 18V5l12-2v13" /><circle cx="6" cy="18" r="3" /><circle cx="18" cy="16" r="3" /></svg>
);
export const IconArchive = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><rect x="3" y="4" width="18" height="4" rx="1" /><path d="M5 8v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8" /><line x1="10" y1="12" x2="14" y2="12" /></svg>
);
export const IconUpload = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" /><polyline points="17 8 12 3 7 8" /><line x1="12" y1="3" x2="12" y2="15" /></svg>
);
export const IconDownload = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" /><polyline points="7 10 12 15 17 10" /><line x1="12" y1="15" x2="12" y2="3" /></svg>
);
export const IconFolderPlus = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" /><line x1="12" y1="11" x2="12" y2="17" /><line x1="9" y1="14" x2="15" y2="14" /></svg>
);
export const IconFilePlus = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" /><polyline points="14 2 14 8 20 8" /><line x1="12" y1="18" x2="12" y2="12" /><line x1="9" y1="15" x2="15" y2="15" /></svg>
);
export const IconSearch = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="11" cy="11" r="7" /><line x1="21" y1="21" x2="16.2" y2="16.2" /></svg>
);
export const IconList = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><line x1="8" y1="6" x2="21" y2="6" /><line x1="8" y1="12" x2="21" y2="12" /><line x1="8" y1="18" x2="21" y2="18" /><circle cx="4" cy="6" r="1" /><circle cx="4" cy="12" r="1" /><circle cx="4" cy="18" r="1" /></svg>
);
export const IconGrid = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><rect x="3" y="3" width="7" height="7" rx="1" /><rect x="14" y="3" width="7" height="7" rx="1" /><rect x="14" y="14" width="7" height="7" rx="1" /><rect x="3" y="14" width="7" height="7" rx="1" /></svg>
);
export const IconShare = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="18" cy="5" r="3" /><circle cx="6" cy="12" r="3" /><circle cx="18" cy="19" r="3" /><line x1="8.6" y1="13.5" x2="15.4" y2="17.5" /><line x1="15.4" y1="6.5" x2="8.6" y2="10.5" /></svg>
);
export const IconLink = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7" /><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7" /></svg>
);
export const IconKey = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="7.5" cy="15.5" r="4.5" /><path d="M10.7 12.3 21 2" /><path d="M17 6l3 3" /></svg>
);
export const IconSettings = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" /></svg>
);
export const IconTrash = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><polyline points="3 6 5 6 21 6" /><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6" /><path d="M10 11v6M14 11v6M9 6V4h6v2" /></svg>
);
export const IconEdit = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M12 20h9" /><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4 12.5-12.5z" /></svg>
);
export const IconMove = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><polyline points="15 18 21 12 15 6" /><path d="M3 12h18" /></svg>
);
export const IconHome = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z" /></svg>
);
export const IconClose = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><line x1="18" y1="6" x2="6" y2="18" /><line x1="6" y1="6" x2="18" y2="18" /></svg>
);
export const IconChevronLeft = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><polyline points="15 18 9 12 15 6" /></svg>
);
export const IconChevronRight = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><polyline points="9 18 15 12 9 6" /></svg>
);
export const IconMenu = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><line x1="3" y1="6" x2="21" y2="6" /><line x1="3" y1="12" x2="21" y2="12" /><line x1="3" y1="18" x2="21" y2="18" /></svg>
);
export const IconMore = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="12" cy="5" r="1.2" /><circle cx="12" cy="12" r="1.2" /><circle cx="12" cy="19" r="1.2" /></svg>
);
export const IconSun = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" /></svg>
);
export const IconMoon = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z" /></svg>
);
export const IconLogout = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" /><polyline points="16 17 21 12 16 7" /><line x1="21" y1="12" x2="9" y2="12" /></svg>
);
export const IconCheck = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><polyline points="20 6 9 17 4 12" /></svg>
);
export const IconCopy = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><rect x="9" y="9" width="13" height="13" rx="2" /><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" /></svg>
);
export const IconZoom = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><circle cx="11" cy="11" r="7" /><line x1="21" y1="21" x2="16.2" y2="16.2" /><line x1="11" y1="8" x2="11" y2="14" /><line x1="8" y1="11" x2="14" y2="11" /></svg>
);
export const IconPip = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><rect x="2" y="4" width="20" height="16" rx="2" /><rect x="12" y="10" width="8" height="6" rx="1" /></svg>
);
export const IconPlay = ({ size, className }: IconProps) => (
  <svg {...p(size, className)} fill="currentColor" stroke="none"><polygon points="6 4 20 12 6 20 6 4" /></svg>
);
export const IconShield = ({ size, className }: IconProps) => (
  <svg {...p(size, className)}><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" /></svg>
);
