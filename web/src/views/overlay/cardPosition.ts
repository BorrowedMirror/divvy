import type { OverlayLayout } from "@src/bindings";

export const EDGE = 8;
/** How much of a dragged card must stay on screen (px). */
const MIN_VISIBLE = 120;

/** Keep the card inside the covering window horizontally; vertically it may move anywhere that
 * leaves at least `MIN_VISIBLE` px of it on screen (a tall card then gets shorter and scrolls).
 * The backend already places the card so it fits when the panel opens. */
export function cardPosition(layout: OverlayLayout, width = 420): { left: number; top: number } {
  const maxLeft = Math.max(EDGE, window.innerWidth - width - EDGE);
  const maxTop = Math.max(0, window.innerHeight - MIN_VISIBLE);
  return { left: Math.min(Math.max(layout.x ?? 0, 0), maxLeft), top: Math.min(Math.max(layout.y ?? 0, 0), maxTop) };
}
