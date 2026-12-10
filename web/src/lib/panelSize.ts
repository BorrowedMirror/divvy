/** Mirror of the price panel size limits in internal/config (CSS px, before the panel scale). */
export const PANEL_WIDTH = { default: 420, min: 360, max: 960 } as const;
export const PANEL_MAX_HEIGHT = { min: 200, max: 4000 } as const;

/** Space between the filters and the results when they sit side by side (px). */
const SIDE_GAP = 20;

/** A grip drag must move this far on an axis before it changes that axis (px). */
export const RESIZE_THRESHOLD = 4;

/** `width` is one column (the setting); `maxHeight` 0 fits the screen. */
export type PanelSize = { width: number; maxHeight: number };

export function cardWidth(width: number, side: boolean): number {
  return side ? width * 2 + SIDE_GAP : width;
}

function columnWidth(card: number, side: boolean): number {
  return side ? (card - SIDE_GAP) / 2 : card;
}

const clamp = (v: number, lo: number, hi: number) => Math.round(Math.min(Math.max(v, lo), hi));

export const clampPanelWidth = (w: number) => clamp(w, PANEL_WIDTH.min, PANEL_WIDTH.max);

export const clampPanelMaxHeight = (h: number) => clamp(h, PANEL_MAX_HEIGHT.min, PANEL_MAX_HEIGHT.max);

export function validPanelWidth(w: number | null): boolean {
  return w !== null && Number.isInteger(w) && w >= PANEL_WIDTH.min && w <= PANEL_WIDTH.max;
}

export function validPanelMaxHeight(h: number | null): boolean {
  return h === 0 || (h !== null && Number.isInteger(h) && h >= PANEL_MAX_HEIGHT.min && h <= PANEL_MAX_HEIGHT.max);
}

/** The card's box when a grip drag started (CSS px). */
export type ResizeStart = { cardWidth: number; cardHeight: number; side: boolean };

/**
 * The panel size after dragging the grip by `dx, dy` from `start`. An axis the drag has not moved
 * past `RESIZE_THRESHOLD` keeps `current`'s value, so a sideways drag leaves a fit-to-screen
 * height alone.
 */
export function resizedPanel(
  start: ResizeStart,
  current: PanelSize,
  dx: number,
  dy: number,
  moved: { x: boolean; y: boolean },
): PanelSize {
  return {
    width: moved.x ? clampPanelWidth(columnWidth(start.cardWidth + dx, start.side)) : current.width,
    maxHeight: moved.y ? clampPanelMaxHeight(start.cardHeight + dy) : current.maxHeight,
  };
}
