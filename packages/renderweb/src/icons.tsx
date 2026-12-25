import type { ReactNode, SVGProps } from "react";

/**
 * A small inline icon set (lucide geometry, 24px grid, 2px stroke). Inline so
 * the renderer has no icon dependency and every glyph sits in a square box:
 * a rotating icon rotates around its true center.
 */
type IconProps = SVGProps<SVGSVGElement> & { size?: number };

function icon(paths: ReactNode, name: string) {
  function Icon({ size = 16, className, ...rest }: IconProps) {
    return (
      <svg
        aria-hidden="true"
        focusable="false"
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth={2}
        strokeLinecap="round"
        strokeLinejoin="round"
        className={`shrink-0 ${className ?? ""}`}
        {...rest}
      >
        {paths}
      </svg>
    );
  }
  Icon.displayName = name;
  return Icon;
}

export const CheckIcon = icon(<path d="M20 6 9 17l-5-5" />, "CheckIcon");
export const CheckCircleIcon = icon(
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="m8.5 12 2.5 2.5 4.5-5" />
  </>,
  "CheckCircleIcon",
);
export const XCircleIcon = icon(
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="m15 9-6 6M9 9l6 6" />
  </>,
  "XCircleIcon",
);
export const CircleIcon = icon(<circle cx="12" cy="12" r="8" />, "CircleIcon");
export const XIcon = icon(<path d="M18 6 6 18M6 6l12 12" />, "XIcon");
export const SmilePlusIcon = icon(
  <path d="M21.8 13.5a10 10 0 1 1-11.3-11.3M8 14a4.5 4.5 0 0 0 8 0M9 9h.01M15 9h.01M19 2v6M16 5h6" />,
  "SmilePlusIcon",
);
export const PlusIcon = icon(<path d="M12 5v14M5 12h14" />, "PlusIcon");
export const UploadIcon = icon(
  <path d="M12 16V3m-5 5 5-5 5 5M4 16v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4" />,
  "UploadIcon",
);
export const ShareIcon = icon(
  <path d="M12 16V3m-5 5 5-5 5 5M5 13v7a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-7" />,
  "ShareIcon",
);
export const ChevronDownIcon = icon(<path d="m6 9 6 6 6-6" />, "ChevronDownIcon");
export const ChevronLeftIcon = icon(<path d="m15 18-6-6 6-6" />, "ChevronLeftIcon");
export const ChevronRightIcon = icon(<path d="m9 18 6-6-6-6" />, "ChevronRightIcon");
export const CopyIcon = icon(
  <>
    <rect x="9" y="9" width="12" height="12" rx="2" />
    <path d="M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1" />
  </>,
  "CopyIcon",
);
export const TextSelectIcon = icon(
  <path d="M9 4H7a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h2M15 4h2a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-2M9 9h6M12 9v6" />,
  "TextSelectIcon",
);
export const InfoIcon = icon(
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 16v-4M12 8h.01" />
  </>,
  "InfoIcon",
);
export const AlertTriangleIcon = icon(
  <>
    <path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3" />
    <path d="M12 9v4M12 17h.01" />
  </>,
  "AlertTriangleIcon",
);
export const AlertOctagonIcon = icon(
  <>
    <path d="M7.86 2h8.28L22 7.86v8.28L16.14 22H7.86L2 16.14V7.86z" />
    <path d="M12 8v4M12 16h.01" />
  </>,
  "AlertOctagonIcon",
);
export const ThumbsUpIcon = icon(
  <>
    <path d="M7 10v12" />
    <path d="M15 5.88 14 10h5.83a2 2 0 0 1 1.92 2.56l-2.33 8A2 2 0 0 1 17.5 22H4a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2h2.76a2 2 0 0 0 1.79-1.11L12 2a3.13 3.13 0 0 1 3 3.88" />
  </>,
  "ThumbsUpIcon",
);
export const ThumbsDownIcon = icon(
  <>
    <path d="M17 14V2" />
    <path d="M9 18.12 10 14H4.17a2 2 0 0 1-1.92-2.56l2.33-8A2 2 0 0 1 6.5 2H20a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-2.76a2 2 0 0 0-1.79 1.11L12 22a3.13 3.13 0 0 1-3-3.88" />
  </>,
  "ThumbsDownIcon",
);
export const CloudIcon = icon(
  <path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z" />,
  "CloudIcon",
);
export const LibraryIcon = icon(<path d="M4 5v15M9 3v17M14 6v14M17 4l4 16" />, "LibraryIcon");
export const FileIcon = icon(
  <>
    <path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7z" />
    <path d="M14 2v5h6" />
  </>,
  "FileIcon",
);
export const TerminalIcon = icon(<path d="m4 17 6-6-6-6M12 19h8" />, "TerminalIcon");
export const CodeIcon = icon(<path d="m8 6-6 6 6 6M16 6l6 6-6 6M14 3l-4 18" />, "CodeIcon");
export const SaveIcon = icon(
  <>
    <path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h12l4 4v12a2 2 0 0 1-2 2Z" />
    <path d="M7 3v6h10V3M7 21v-8h10v8" />
  </>,
  "SaveIcon",
);
export const WrapIcon = icon(
  <path d="M3 6h18M3 12h14a4 4 0 0 1 0 8h-4m2-2-2 2 2 2M3 18h4" />,
  "WrapIcon",
);
export const DiffIcon = icon(
  <path d="M9 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h4M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4M7 9h4M9 7v4M13 16h4" />,
  "DiffIcon",
);
export const StickyNoteIcon = icon(
  <path d="M16 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10l6-6V5a2 2 0 0 0-2-2h-3ZM15 21v-6h6M7 8h10M7 12h6" />,
  "StickyNoteIcon",
);
export const MessageSquareIcon = icon(
  <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2ZM7 8h10M7 12h6" />,
  "MessageSquareIcon",
);
export const ExternalLinkIcon = icon(
  <path d="M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />,
  "ExternalLinkIcon",
);
export const ListChecksIcon = icon(
  <path d="m3 17 2 2 4-4M3 7l2 2 4-4M13 6h8M13 12h8M13 18h8" />,
  "ListChecksIcon",
);
export const BrainIcon = icon(
  <>
    <path d="M12 5a3 3 0 1 0-5.997.125 4 4 0 0 0-2.526 5.77 4 4 0 0 0 .556 6.588A4 4 0 1 0 12 18Z" />
    <path d="M12 5a3 3 0 1 1 5.997.125 4 4 0 0 1 2.526 5.77 4 4 0 0 1-.556 6.588A4 4 0 1 1 12 18Z" />
    <path d="M15 13a4.5 4.5 0 0 1-3-4 4.5 4.5 0 0 1-3 4" />
  </>,
  "BrainIcon",
);
export const ArrowUpIcon = icon(<path d="m5 12 7-7 7 7M12 19V5" />, "ArrowUpIcon");
export const ArrowLeftIcon = icon(<path d="m12 19-7-7 7-7M19 12H5" />, "ArrowLeftIcon");
export const ArrowDownIcon = icon(<path d="M12 5v14M19 12l-7 7-7-7" />, "ArrowDownIcon");
export const PaperclipIcon = icon(
  <path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48" />,
  "PaperclipIcon",
);
export const SparkleIcon = icon(
  <path d="M12 3l1.9 5.8L19.7 10.7 13.9 12.6 12 18.4 10.1 12.6 4.3 10.7 10.1 8.8z" />,
  "SparkleIcon",
);

export const HourglassIcon = icon(
  <path d="M6 2h12M6 22h12M7 2v4.5a5 5 0 0 0 2.2 4.1L12 12l2.8-1.4A5 5 0 0 0 17 6.5V2M7 22v-4.5a5 5 0 0 1 2.2-4.1L12 12l2.8 1.4a5 5 0 0 1 2.2 4.1V22" />,
  "HourglassIcon",
);
export const PauseIcon = icon(<path d="M9 5v14M15 5v14" />, "PauseIcon");
export const PlayIcon = icon(<path d="M7 4.5v15l12-7.5z" />, "PlayIcon");
export const FastForwardIcon = icon(
  <>
    <path d="M3 6v12l9-6z" />
    <path d="M12 6v12l9-6z" />
  </>,
  "FastForwardIcon",
);
export const HandIcon = icon(
  <>
    <path d="M18 11V6a2 2 0 0 0-4 0" />
    <path d="M14 10V4a2 2 0 0 0-4 0v2" />
    <path d="M10 10.5V6a2 2 0 0 0-4 0v8" />
    <path d="M18 8a2 2 0 1 1 4 0v6a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.86-5.99-2.34l-3.6-3.6a2 2 0 0 1 2.83-2.82L7 15" />
  </>,
  "HandIcon",
);
export const BanIcon = icon(
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="m5.6 5.6 12.8 12.8" />
  </>,
  "BanIcon",
);
export const DownloadIcon = icon(<path d="M12 3v12M7 10l5 5 5-5M5 21h14" />, "DownloadIcon");
/** A storefront: the Store, where agents and teams (and later more) are added to a workspace. */
export const StoreIcon = icon(
  <>
    <path d="m2 7 4.41-4.41A2 2 0 0 1 7.83 2h8.34a2 2 0 0 1 1.42.59L22 7" />
    <path d="M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8" />
    <path d="M15 22v-4a2 2 0 0 0-2-2h-2a2 2 0 0 0-2 2v4" />
    <path d="M2 7h20" />
    <path d="M22 7v3a2 2 0 0 1-2 2 2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 16 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 12 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 8 12a2.7 2.7 0 0 1-1.59-.63.7.7 0 0 0-.82 0A2.7 2.7 0 0 1 4 12a2 2 0 0 1-2-2V7" />
  </>,
  "StoreIcon",
);
export const GripIcon = icon(
  <path d="M9 6h.01M9 12h.01M9 18h.01M15 6h.01M15 12h.01M15 18h.01" strokeWidth={3} />,
  "GripIcon",
);
export const MicIcon = icon(
  <>
    <rect x="9" y="2" width="6" height="13" rx="3" />
    <path d="M19 10v2a7 7 0 0 1-14 0v-2M12 19v3" />
  </>,
  "MicIcon",
);
export const AudioLinesIcon = icon(
  <path d="M2 10v3M6 6v11M10 3v18M14 8v7M18 5v13M22 10v3" />,
  "AudioLinesIcon",
);
export const BotIcon = icon(
  <>
    <rect x="4" y="8" width="16" height="12" rx="3" />
    <path d="M12 8V4M9 13v2M15 13v2" />
  </>,
  "BotIcon",
);
export const RefreshIcon = icon(
  <path d="M3 12a9 9 0 0 1 15.5-6.2L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.5 6.2L3 16M3 21v-5h5" />,
  "RefreshIcon",
);
export const ClockIcon = icon(
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 7v5l3 2" />
  </>,
  "ClockIcon",
);
export const CalendarIcon = icon(
  <>
    <rect x="3" y="5" width="18" height="16" rx="2" />
    <path d="M16 3v4M8 3v4M3 11h18" />
  </>,
  "CalendarIcon",
);
export const GaugeIcon = icon(<path d="M12 14l4-4M3.3 19a10 10 0 1 1 17.4 0" />, "GaugeIcon");
export const MegaphoneIcon = icon(
  <>
    <path d="m3 11 18-5v12L3 14v-3z" />
    <path d="M11.6 16.8a3 3 0 1 1-5.8-1.6" />
  </>,
  "MegaphoneIcon",
);
export const ShieldIcon = icon(
  <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10" />,
  "ShieldIcon",
);
export const ZapIcon = icon(<path d="M13 2 3 14h9l-1 8 10-12h-9z" />, "ZapIcon");
export const MessageIcon = icon(
  <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />,
  "MessageIcon",
);
export const EyeIcon = icon(
  <>
    <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12" />
    <circle cx="12" cy="12" r="3" />
  </>,
  "EyeIcon",
);
export const EyeOffIcon = icon(
  <path d="m3 3 18 18M10.6 10.6a2 2 0 0 0 2.8 2.8M9.9 5.2A10.8 10.8 0 0 1 12 5c7 0 10 7 10 7a16.3 16.3 0 0 1-3.1 4.1M6.3 6.3A17.4 17.4 0 0 0 2 12s3 7 10 7a10.5 10.5 0 0 0 5.7-1.7" />,
  "EyeOffIcon",
);
export const ArrowUpDownIcon = icon(<path d="m7 15 5 5 5-5M7 9l5-5 5 5" />, "ArrowUpDownIcon");
export const PencilIcon = icon(
  <path d="M17 3a2.85 2.85 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z" />,
  "PencilIcon",
);

export const FolderIcon = icon(
  <path d="M20 20H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2Z" />,
  "FolderIcon",
);
/** A project is a folder with a second edge underneath. */
export const ProjectIcon = icon(
  <>
    <path d="M4 4h5l2 3h9a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Z" />
    <path d="M5 21h14" />
  </>,
  "ProjectIcon",
);
export const LayersIcon = icon(
  <path d="m12 3 9 5-9 5-9-5 9-5Zm-9 9 9 5 9-5M3 16l9 5 9-5" />,
  "LayersIcon",
);
export const UsersIcon = icon(
  <>
    <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2m20 0v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75" />
    <circle cx="9" cy="7" r="4" />
  </>,
  "UsersIcon",
);
export const FolderOpenIcon = icon(
  <path d="M6 20h14l3-10H9L6 20Zm0 0H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v1" />,
  "FolderOpenIcon",
);
export const FolderPlusIcon = icon(
  <>
    <path d="M20 20H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2Z" />
    <path d="M12 10v7m-3.5-3.5h7" />
  </>,
  "FolderPlusIcon",
);
export const ComposeIcon = icon(
  <>
    <path d="M12 4H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-7" />
    <path d="m16 3 5 5M10 14l-1 4 4-1L22 8a2.12 2.12 0 0 0-5-5Z" />
  </>,
  "ComposeIcon",
);
export const HistoryIcon = icon(
  <>
    <path d="M3 11a9 9 0 1 1 2.6 7.4M3 4v7h7" />
    <path d="M12 7v5l3 2" />
  </>,
  "HistoryIcon",
);
export const MaximizeIcon = icon(
  <path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7" />,
  "MaximizeIcon",
);
/** Two arrows closing on a line: older messages folded into a summary. */
export const CompactIcon = icon(
  <path d="M12 22v-6M12 8V2M9 19l3-3 3 3M9 5l3 3 3-3M2 12h2M8 12h2M14 12h2M20 12h2" />,
  "CompactIcon",
);
export const MinimizeIcon = icon(
  <path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7" />,
  "MinimizeIcon",
);
export const ColumnsIcon = icon(
  <>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M12 3v18" />
  </>,
  "ColumnsIcon",
);
export const PanelLeftOpenIcon = icon(
  <>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M9 3v18m4-12 3 3-3 3" />
  </>,
  "PanelLeftOpenIcon",
);
export const PanelLeftCloseIcon = icon(
  <>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M9 3v18m7-12-3 3 3 3" />
  </>,
  "PanelLeftCloseIcon",
);
export const PanelRightIcon = icon(
  <>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M15 3v18" />
  </>,
  "PanelRightIcon",
);
export const SettingsIcon = icon(
  <>
    <path d="m9 3-.6 2.4-2.1 1.2L4 6l-2 3 1.8 1.8v2.4L2 15l2 3 2.3-.6 2.1 1.2L9 21h6l.6-2.4 2.1-1.2L20 18l2-3-1.8-1.8v-2.4L22 9l-2-3-2.3.6-2.1-1.2L15 3Z" />
    <circle cx="12" cy="12" r="3" />
  </>,
  "SettingsIcon",
);
export const UserIcon = icon(
  <>
    <circle cx="12" cy="8" r="4" />
    <path d="M4 21v-2a8 8 0 0 1 16 0v2" />
  </>,
  "UserIcon",
);
export const MonitorIcon = icon(
  <>
    <rect x="3" y="4" width="18" height="13" rx="2" />
    <path d="M8 21h8m-4-4v4" />
  </>,
  "MonitorIcon",
);
export const SunIcon = icon(
  <>
    <circle cx="12" cy="12" r="4" />
    <path d="M12 2v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
  </>,
  "SunIcon",
);
export const MoonIcon = icon(<path d="M20.9 13A9 9 0 0 1 11 3.1 9 9 0 1 0 20.9 13Z" />, "MoonIcon");
export const PaletteIcon = icon(
  <>
    <path d="M12 3a9 9 0 1 0 0 18h1a2 2 0 0 0 1.4-3.4 1.7 1.7 0 0 1 1.2-2.9H17a4 4 0 0 0 4-4C21 6.4 17 3 12 3Z" />
    <path d="M7.5 10h.01M10 6.5h.01M15 6.5h.01M18 10h.01" />
  </>,
  "PaletteIcon",
);
export const ServerIcon = icon(
  <>
    <rect x="3" y="3" width="18" height="7" rx="2" />
    <rect x="3" y="14" width="18" height="7" rx="2" />
    <path d="M7 6.5h.01M7 17.5h.01" />
  </>,
  "ServerIcon",
);

/** Shared navigation and action glyphs use the same grid and stroke. */
export const BellIcon = icon(
  <path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9M10 21h4" />,
  "BellIcon",
);
export const UserPlusIcon = icon(
  <>
    <circle cx="9" cy="8" r="4" />
    <path d="M2 21v-2a6 6 0 0 1 12 0v2M19 8v6M22 11h-6" />
  </>,
  "UserPlusIcon",
);
export const SearchIcon = icon(
  <>
    <circle cx="11" cy="11" r="7" />
    <path d="m20 20-4-4" />
  </>,
  "SearchIcon",
);
export const AtSignIcon = icon(
  <>
    <circle cx="12" cy="12" r="4" />
    <path d="M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8" />
  </>,
  "AtSignIcon",
);
export const ReplyIcon = icon(<path d="m9 17-5-5 5-5M4 12h10a6 6 0 0 1 6 6" />, "ReplyIcon");
export const ForkIcon = icon(
  <>
    <circle cx="6" cy="4" r="2" />
    <circle cx="18" cy="4" r="2" />
    <circle cx="12" cy="20" r="2" />
    <path d="M6 6v3a6 6 0 0 0 6 6m6-9v3a6 6 0 0 1-6 6v3" />
  </>,
  "ForkIcon",
);
/** A branch off a line of work: a code repository. */
export const GitBranchIcon = icon(
  <>
    <path d="M6 3v12" />
    <circle cx="18" cy="6" r="3" />
    <circle cx="6" cy="18" r="3" />
    <path d="M18 9a9 9 0 0 1-9 9" />
  </>,
  "GitBranchIcon",
);
export const BringBackIcon = icon(
  <path d="m9 10-5 5 5 5M4 15h10a6 6 0 0 0 0-12" />,
  "BringBackIcon",
);
export const RedirectIcon = icon(<path d="m15 4 5 5-5 5M20 9H9a5 5 0 0 0-5 5v6" />, "RedirectIcon");
export const LightbulbIcon = icon(
  <>
    <path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5" />
    <path d="M9 18h6" />
    <path d="M10 22h4" />
  </>,
  "LightbulbIcon",
);
export const WrenchIcon = icon(
  <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.8-3.8a6 6 0 0 1-8 8l-6.9 6.9a2.1 2.1 0 0 1-3-3l6.9-6.9a6 6 0 0 1 8-8l-3.8 3.8Z" />,
  "WrenchIcon",
);
export const BookmarkIcon = icon(
  <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2z" />,
  "BookmarkIcon",
);
export const DatabaseIcon = icon(
  <>
    <ellipse cx="12" cy="5" rx="9" ry="3" />
    <path d="M3 5v14a9 3 0 0 0 18 0V5M3 12a9 3 0 0 0 18 0" />
  </>,
  "DatabaseIcon",
);
export const PlugIcon = icon(
  <path d="M12 22v-5M8 3v5M16 3v5M5 8h14M7 8v4a5 5 0 0 0 10 0V8" />,
  "PlugIcon",
);
export const MailIcon = icon(
  <>
    <rect x="2" y="4" width="20" height="16" rx="2" />
    <path d="m22 7-10 6L2 7" />
  </>,
  "MailIcon",
);
export const NetworkIcon = icon(
  <>
    <rect x="9" y="2" width="6" height="6" rx="1" />
    <rect x="2" y="16" width="6" height="6" rx="1" />
    <rect x="16" y="16" width="6" height="6" rx="1" />
    <path d="M12 8v4M5 16v-4h14v4" />
  </>,
  "NetworkIcon",
);
export const ClipboardListIcon = icon(
  <>
    <rect x="8" y="2" width="8" height="4" rx="1" />
    <path d="M8 4H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2h-2M10 11h6M10 16h6M7 11h.01M7 16h.01" />
  </>,
  "ClipboardListIcon",
);
export const SlidersIcon = icon(
  <path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6" />,
  "SlidersIcon",
);
export const ScrollTextIcon = icon(
  <path d="M8 21h12a2 2 0 0 0 2-2v-3H10v3a2 2 0 0 1-4 0V5a2 2 0 0 0-4 0v3h4M4 3h14a2 2 0 0 1 2 2v11M10 7h6M10 11h6" />,
  "ScrollTextIcon",
);
export const PinIcon = icon(<path d="M16 9V3H8v6l-3 3v2h14v-2l-3-3M12 14v8M6 3h12" />, "PinIcon");
export const LogOutIcon = icon(
  <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9" />,
  "LogOutIcon",
);
export const InboxIcon = icon(
  <path d="M4 4h16l2 10v6H2v-6L4 4ZM2 14h6l2 3h4l2-3h6" />,
  "InboxIcon",
);
export const ArchiveIcon = icon(
  <path d="M3 3h18v5H3zM5 8v11a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8M10 12h4" />,
  "ArchiveIcon",
);
export const TrashIcon = icon(
  <path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2M10 11v6M14 11v6" />,
  "TrashIcon",
);
/** A shortened path, in a breadcrumb. An overflow menu is `EllipsisVerticalIcon`. */
export const EllipsisIcon = icon(
  <>
    <circle cx="5" cy="12" r="1" />
    <circle cx="12" cy="12" r="1" />
    <circle cx="19" cy="12" r="1" />
  </>,
  "EllipsisIcon",
);
/** The overflow menu, everywhere: one glyph, and the last control in its row (DES-176). */
export const EllipsisVerticalIcon = icon(
  <>
    <circle cx="12" cy="5" r="1" />
    <circle cx="12" cy="12" r="1" />
    <circle cx="12" cy="19" r="1" />
  </>,
  "EllipsisVerticalIcon",
);

/**
 * In-progress ring. The SVG box itself rotates, so the ring spins in place
 * around the center of a square box instead of orbiting a text baseline.
 */
export function Spinner({ size = 16, className }: { size?: number; className?: string }) {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      className={`aui-spinner block shrink-0 ${className ?? ""}`}
    >
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeOpacity="0.2" strokeWidth="2.5" />
      <path
        d="M21 12a9 9 0 0 0-9-9"
        stroke="currentColor"
        strokeWidth="2.5"
        strokeLinecap="round"
      />
    </svg>
  );
}
