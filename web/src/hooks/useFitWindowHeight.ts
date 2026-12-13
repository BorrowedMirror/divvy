import type { RefObject } from "react";
import { useEffect, useRef } from "react";

import { commands } from "@src/bindings";

/**
 * Keep the window exactly as tall as `ref`'s content, up to `maxHeight`: measures it with a
 * ResizeObserver and asks the backend to resize the window (`resize_overlay`), which clamps to the
 * monitor. Only content taller than that ends up scrolling.
 */
export function useFitWindowHeight<T extends HTMLElement>(
  content?: RefObject<HTMLElement | null>,
  extraHeight: () => number = () => 0,
  maxHeight: () => number = () => Number.POSITIVE_INFINITY,
) {
  const ref = useRef<T | null>(null);
  const extraRef = useRef(extraHeight);
  const maxRef = useRef(maxHeight);
  useEffect(() => {
    extraRef.current = extraHeight;
    maxRef.current = maxHeight;
  });
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let last = 0;
    let lastWidth = 0;
    let frame = 0;
    let scheduled = false;
    const report = () => {
      scheduled = false;
      const rect = el.getBoundingClientRect();
      // With `content`, report the content's full height (the card may be capped and scroll).
      const inner = content?.current;
      const full = inner ? inner.getBoundingClientRect().height + extraRef.current() : rect.height;
      const height = Math.ceil(Math.min(full, maxRef.current()));
      const width = Math.ceil(rect.width);
      if (height > 0 && (Math.abs(height - last) >= 1 || Math.abs(width - lastWidth) >= 1)) {
        last = height;
        lastWidth = width;
        void commands.resizeOverlay(width, height);
      }
    };
    const observer = new ResizeObserver(() => {
      if (scheduled) return;
      scheduled = true;
      frame = requestAnimationFrame(report);
    });
    observer.observe(el);
    if (content?.current) observer.observe(content.current);
    report();
    return () => {
      observer.disconnect();
      if (scheduled) cancelAnimationFrame(frame);
    };
  }, [content]);
  return ref;
}
