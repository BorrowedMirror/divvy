import type { RefObject } from "react";
import { useRef } from "react";

import { useTranslation } from "react-i18next";

import { GripIcon } from "@components/icons";
import type { PanelSize, ResizeStart } from "@lib/panelSize";
import { PANEL_WIDTH, RESIZE_THRESHOLD, clampPanelMaxHeight, clampPanelWidth, resizedPanel } from "@lib/panelSize";
import { commands } from "@src/bindings";

const KEY_STEP = 20;

type Drag = {
  id: number;
  x: number;
  y: number;
  start: ResizeStart;
  moved: { x: boolean; y: boolean };
  size: PanelSize;
};

/**
 * The corner grip that resizes the price panel: dragging sets the column width and the maximum
 * height, shown live through `onResize` and saved on release through `onCommit`. Arrow keys
 * resize too, and a double click goes back to the default size.
 */
export function ResizeGrip({
  cardRef,
  side,
  size,
  onResize,
  onCommit,
}: {
  cardRef: RefObject<HTMLElement | null>;
  side: boolean;
  size: PanelSize;
  onResize: (live: PanelSize | null) => void;
  onCommit: (size: PanelSize) => void;
}) {
  const { t } = useTranslation();
  const dragRef = useRef<Drag | null>(null);

  const end = (e: React.PointerEvent<HTMLElement>, keep: boolean) => {
    const d = dragRef.current;
    if (!d || d.id !== e.pointerId) return;
    dragRef.current = null;
    e.currentTarget.releasePointerCapture?.(e.pointerId);
    void commands.resizeCard(false);
    if (keep && (d.moved.x || d.moved.y)) onCommit(d.size);
    else onResize(null);
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLElement>) => {
    const sign = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (sign === undefined) return;
    e.preventDefault();
    const next = { ...size };
    if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
      next.width = clampPanelWidth(size.width + sign * KEY_STEP);
    } else {
      // A fit-to-screen panel starts from the height it has now.
      const from = size.maxHeight || (cardRef.current?.getBoundingClientRect().height ?? 0);
      next.maxHeight = clampPanelMaxHeight(from + sign * KEY_STEP);
    }
    if (next.width !== size.width || next.maxHeight !== size.maxHeight) onCommit(next);
  };

  return (
    <button
      type="button"
      aria-label={t("overlay.resize")}
      title={t("overlay.resizeHint")}
      data-testid="resize-grip"
      className="absolute right-0 bottom-0 z-10 flex h-4 w-4 cursor-nwse-resize touch-none items-end justify-end rounded-br-xl text-muted outline-none hover:text-fg focus-visible:ring-2 focus-visible:ring-accent"
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        const card = cardRef.current?.getBoundingClientRect();
        if (!card) return;
        e.preventDefault();
        e.stopPropagation();
        e.currentTarget.setPointerCapture?.(e.pointerId);
        dragRef.current = {
          id: e.pointerId,
          x: e.clientX,
          y: e.clientY,
          start: { cardWidth: card.width, cardHeight: card.height, side },
          moved: { x: false, y: false },
          size,
        };
        void commands.resizeCard(true);
      }}
      onPointerMove={(e) => {
        const d = dragRef.current;
        if (!d || d.id !== e.pointerId) return;
        const dx = e.clientX - d.x;
        const dy = e.clientY - d.y;
        d.moved = {
          x: d.moved.x || Math.abs(dx) >= RESIZE_THRESHOLD,
          y: d.moved.y || Math.abs(dy) >= RESIZE_THRESHOLD,
        };
        if (!d.moved.x && !d.moved.y) return;
        d.size = resizedPanel(d.start, size, dx, dy, d.moved);
        onResize(d.size);
      }}
      onPointerUp={(e) => end(e, true)}
      onPointerCancel={(e) => end(e, false)}
      onLostPointerCapture={(e) => end(e, true)}
      onDoubleClick={() => onCommit({ width: PANEL_WIDTH.default, maxHeight: 0 })}
      onKeyDown={onKeyDown}
    >
      <GripIcon />
    </button>
  );
}
