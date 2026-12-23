import type { SVGProps } from "react";

const base: SVGProps<SVGSVGElement> = {
  width: 14,
  height: 14,
  viewBox: "0 0 16 16",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.6,
  strokeLinecap: "round",
  strokeLinejoin: "round",
};

export const GearIcon = () => (
  <svg {...base} aria-hidden="true">
    <circle cx="8" cy="8" r="2.2" />
    <path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4" />
  </svg>
);

export const PinIcon = ({ filled }: { filled?: boolean }) => (
  <svg {...base} aria-hidden="true">
    <path d="M6 2h4l-.5 4 2.5 2.5H4L6.5 6 6 2Z" fill={filled ? "currentColor" : "none"} />
    <path d="M8 8.5V14" />
  </svg>
);

export const CloseIcon = () => (
  <svg {...base} aria-hidden="true">
    <path d="M4 4l8 8M12 4l-8 8" />
  </svg>
);

export const GripIcon = () => (
  <svg {...base} width={12} height={12} aria-hidden="true">
    <path d="M14 6 6 14M14 10.5 10.5 14" />
  </svg>
);

export const ExternalIcon = () => (
  <svg {...base} aria-hidden="true">
    <path d="M9 3h4v4M13 3 7.5 8.5M11 9.5V13H3V5h3.5" />
  </svg>
);

const navBase: SVGProps<SVGSVGElement> = { ...base, width: 16, height: 16, className: "shrink-0" };

export const SlidersIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M2.5 4.5h6M11.5 4.5h2M2.5 11.5h2M7.5 11.5h6" />
    <circle cx="10" cy="4.5" r="1.5" />
    <circle cx="6" cy="11.5" r="1.5" />
  </svg>
);

export const KeyboardIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <rect x="1.5" y="4" width="13" height="8" rx="1.5" />
    <path d="M4.5 7h.01M7 7h.01M9.5 7h.01M12 7h.01M5 9.5h6" />
  </svg>
);

export const ChatIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M2.5 3.5h11v7h-6l-3 2.5v-2.5h-2z" />
  </svg>
);

export const TradeIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M3 5.5h10l-2.5-2.5M13 10.5H3l2.5 2.5" />
  </svg>
);

export const ScaleIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M8 2.5v11M5 13.5h6M3 4.5h10M3 4.5l-1.5 4.5h3zM13 4.5l-1.5 4.5h3z" />
  </svg>
);

export const ListIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <rect x="2" y="2.5" width="12" height="4.5" rx="1" />
    <path d="M2.5 10h11M2.5 13h7" />
  </svg>
);

export const ArrowUpIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M8 13V3M4 7l4-4 4 4" />
  </svg>
);

export const ArrowDownIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M8 3v10M4 9l4 4 4-4" />
  </svg>
);

export const LayersIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <rect x="2" y="2.5" width="8" height="7" rx="1" />
    <rect x="6" y="6.5" width="8" height="7" rx="1" />
  </svg>
);

export const DiamondIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M8 1.8 14.2 8 8 14.2 1.8 8z" />
  </svg>
);

export const MonitorIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <rect x="1.5" y="2.5" width="13" height="8.5" rx="1" />
    <path d="M6 14h4M8 11v3" />
  </svg>
);

export const PulseIcon = () => (
  <svg {...navBase} aria-hidden="true">
    <path d="M1.5 8.5h3l1.5-4 3 7 1.5-3h4" />
  </svg>
);

export const RarityIcon = () => (
  <svg width="8" height="8" viewBox="0 0 8 8" aria-hidden="true">
    <path d="M4 0 8 4 4 8 0 4Z" fill="currentColor" />
  </svg>
);

export const WarningIcon = () => (
  <svg {...base} width={11} height={11} strokeWidth={1.8} aria-hidden="true">
    <path d="M8 2 1.5 13.5h13L8 2ZM8 6.5v3.2M8 11.6v.01" />
  </svg>
);
