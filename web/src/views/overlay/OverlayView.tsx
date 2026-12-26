import { Fragment, useCallback, useEffect, useRef, useState } from "react";

import { useTranslation } from "react-i18next";

import { CloseIcon, GearIcon, PinIcon } from "@components/icons";
import { Button, IconButton, NumberInput, Segmented, SelectField, Spinner } from "@components/ui";
import { useLeagues, useQueryPrice, useSettingsQuery } from "@hooks/queries";
import { useAutoHide } from "@hooks/useAutoHide";
import { useBackendEvent } from "@hooks/useBackendEvent";
import { useCommand } from "@hooks/useCommand";
import { useCountdown } from "@hooks/useCountdown";
import { useFitWindowHeight } from "@hooks/useFitWindowHeight";
import { formatChord, isUnbound } from "@lib/chord";
import { cx } from "@lib/cx";
import { toIpcError } from "@lib/ipc";
import type { PanelSize } from "@lib/panelSize";
import { PANEL_WIDTH, cardWidth } from "@lib/panelSize";
import type {
  FilterSet_Serialize,
  ItemCopied_Serialize,
  OnlineStatus,
  OverlayLayout,
  ResultsLayout,
} from "@src/bindings";
import { commands, events } from "@src/bindings";
import { useOverlayStore } from "@stores/overlay";
import { BuildCompare } from "@views/overlay/BuildCompare";
import { EDGE, cardPosition } from "@views/overlay/cardPosition";
import { MiscFilters, StatFilters } from "@views/overlay/Filters";
import { ItemHeader } from "@views/overlay/ItemHeader";
import { ItemLinks } from "@views/overlay/ItemLinks";
import { ResizeGrip } from "@views/overlay/ResizeGrip";
import { ErrorNotice, Results } from "@views/overlay/Results";
import { WaystoneMods } from "@views/overlay/WaystoneMods";

/**
 * Runs `query_price`, discarding responses that a newer query (or a `price-failed` event, via
 * `invalidate`) has superseded.
 */
function usePriceRunner() {
  const mutation = useQueryPrice();
  const seqRef = useRef(0);
  const { mutateAsync } = mutation;
  const invalidate = useCallback(() => {
    seqRef.current += 1;
  }, []);
  const run = useCallback(
    (filters: FilterSet_Serialize) => {
      const id = ++seqRef.current;
      const store = useOverlayStore.getState();
      store.queryStarted();
      mutateAsync(filters).then(
        (summary) => {
          if (id === seqRef.current) useOverlayStore.getState().priceReady(summary);
        },
        (err: unknown) => {
          if (id === seqRef.current) useOverlayStore.getState().priceFailed(toIpcError(err));
        },
      );
    },
    [mutateAsync],
  );
  return { run, invalidate };
}

const isPinned = () => useOverlayStore.getState().pinned;

const sameItem = (a: unknown, b: unknown) => a === b || JSON.stringify(a) === JSON.stringify(b);

export function OverlayView() {
  const { t } = useTranslation();
  const item = useOverlayStore((s) => s.item);
  const filters = useOverlayStore((s) => s.filters);
  const summary = useOverlayStore((s) => s.summary);
  const error = useOverlayStore((s) => s.error);
  const phase = useOverlayStore((s) => s.phase);
  const sections = useOverlayStore((s) => s.sections);
  const pinned = useOverlayStore((s) => s.pinned);
  const retryAt = useOverlayStore((s) => s.retryAt);
  const secondsLeft = useCountdown(retryAt);
  const { run, invalidate } = usePriceRunner();
  const settings = useSettingsQuery().data;
  const command = useCommand();
  const hide = useCallback(() => void command(commands.hideOverlay()), [command]);
  const autoHide = useAutoHide(settings?.overlay.auto_hide_ms ?? 0, isPinned, hide);

  const onItemCopied = useCallback(
    (p: ItemCopied_Serialize) => {
      useOverlayStore.getState().itemCopied(p);
      if (p.sections.includes("price_check")) run(p.filters);
      else invalidate();
    },
    [run, invalidate],
  );
  // `item-copied` is emitted once; a hotkey pressed before this listener was registered (first
  // second after launch) would be lost, so catch up from the backend's snapshot once listening.
  const catchUp = useCallback(() => {
    commands.getOverlaySnapshot().then(
      (snap) => {
        if (snap && !sameItem(snap.item, useOverlayStore.getState().item)) onItemCopied(snap);
      },
      () => {},
    );
  }, [onItemCopied]);
  useBackendEvent(events.itemCopied, onItemCopied, catchUp);
  useBackendEvent(events.priceReady, (p) => useOverlayStore.getState().priceReady(p.summary));
  useBackendEvent(events.priceFailed, (p) => {
    // The backend shows the overlay on copy/query failure; an in-flight result must not overwrite it.
    invalidate();
    useOverlayStore.getState().priceFailed(p.error);
  });
  useBackendEvent(events.overlayState, (p) => useOverlayStore.getState().setOverlayState(p));

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      if (isPinned()) return;
      hide();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [hide]);

  const togglePin = async () => {
    const next = !pinned;
    const res = await command(commands.setOverlayPinned(next));
    if (res.status === "ok") useOverlayStore.getState().setPinned(next);
  };

  const opacity = settings?.overlay.opacity ?? 1;
  const busy = phase === "loading";
  // The window grows with the number of stats instead of scrolling them.

  const resultsSetting = settings?.overlay.results ?? "above";
  const overflow = settings?.overlay.results_overflow ?? "none";
  const stacked = resultsSetting === "above" || resultsSetting === "below";
  const resultsAt: ResultsLayout =
    stacked && overflow !== "none" && (filters?.stats.length ?? 0) > AUTO_SIDE_STATS ? overflow : resultsSetting;
  const side =
    (resultsAt === "left" || resultsAt === "right") && !!item && !!filters && sections.includes("price_check");
  const resultsFirst = resultsAt === "above" || resultsAt === "left";
  const layout = useOverlayLayout();
  const dragHandlers = useCardDrag();
  const { size, setLive, commit: commitSize } = usePanelSize();
  const width = cardWidth(size.width, side);
  const maxHeight = size.maxHeight || undefined;
  // Full content height up to the panel's maximum (not the screen-capped card): the backend
  // places a tall card so it fits on screen.
  const contentRef = useRef<HTMLDivElement | null>(null);
  const fitRef = useFitWindowHeight<HTMLDivElement>(
    contentRef,
    () => CARD_CHROME,
    () => maxHeight ?? Number.POSITIVE_INFINITY,
  );
  const articleRef = useRef<HTMLElement | null>(null);
  useCardRegion(articleRef, layout);
  const keyboard = useCardKeyboard(layout.clear);
  // A clear covering window (Wayland-native, pinned) has no backdrop and takes input only on
  // the card, so it behaves like a card-sized window.
  const backdrop = layout.cover && !layout.clear;

  const priceCheck =
    !item || !filters ? (
      <div className="flex flex-col gap-3 py-4" aria-live="polite">
        {error && <ErrorNotice error={error} secondsLeft={secondsLeft} />}
        <p className="py-4 text-center text-sm text-muted">
          {t("overlay.empty", {
            hotkey:
              settings && !isUnbound(settings.hotkeys.item_summary)
                ? formatChord(settings.hotkeys.item_summary)
                : "Ctrl+D",
          })}
        </p>
      </div>
    ) : (
      <div
        className={side ? "grid grid-cols-2 items-start gap-4" : "flex flex-col gap-3"}
        data-testid="panel-body"
        data-results={resultsAt}
      >
        <div className={cx("flex min-w-0 flex-col gap-3", resultsFirst && "order-2")}>
          <div className="flex flex-col gap-3">
            {item.category === "waystone" && <WaystoneMods item={item} />}
            {filters.unique_candidates.length > 0 && <UniquePicker filters={filters} onPick={run} />}
            <Toolbar filters={filters} />
            <StatFilters filters={filters} />
            <MiscFilters filters={filters} item={item} />
          </div>

          <Button variant="primary" onClick={() => run(filters)} disabled={busy || secondsLeft > 0} className="w-full">
            {secondsLeft > 0 ? t("errors.retryIn", { count: secondsLeft }) : t("overlay.search")}
          </Button>
        </div>

        <div
          className={cx("flex min-w-0 flex-col gap-2", busy && "opacity-70", resultsFirst && "order-1")}
          aria-live="polite"
        >
          {busy && <Spinner label={t("overlay.loading")} />}
          {error && !busy && <ErrorNotice error={error} secondsLeft={secondsLeft} />}
          {summary && !busy && !error && <Results summary={summary} />}
        </div>
      </div>
    );

  const card = (
    // biome-ignore lint/a11y/noStaticElementInteractions: hover only starts and stops auto-hide.
    <div
      ref={fitRef}
      data-testid="overlay-card"
      // As a card-sized window (pinned) the card fills the window exactly and the window is
      // shaped to its rounded corners, so compositor shadows (picom) follow the card.
      // No padding in either layout: the saved position is the card's own corner, so pinned and
      // unpinned open at exactly the same spot (the shadow draws outside the card anyway).
      className={layout.cover ? "absolute w-max" : "relative flex w-max items-start"}
      style={layout.cover ? coverCardStyle(layout, width, maxHeight) : undefined}
      // On the card and its resize grip, which sits over the card's corner. Covering the game,
      // the panel closes only on a backdrop click, Esc or the hotkey.
      onMouseEnter={backdrop ? undefined : autoHide.onMouseEnter}
      onMouseLeave={backdrop ? undefined : autoHide.onMouseLeave}
    >
      <article
        ref={articleRef}
        aria-label={t("overlay.title")}
        style={{ opacity, width, maxHeight: layout.cover ? undefined : maxHeight }}
        onPointerDown={keyboard.onPointerDown}
        onPointerLeave={keyboard.onPointerLeave}
        className={cx(
          "rounded-xl border border-accent/30 bg-surface p-3 text-fg",
          // Over the game the card is capped to the screen and scrolls inside itself, as it does
          // past its maximum height.
          (layout.cover || maxHeight !== undefined) && "overflow-y-auto overscroll-contain",
          layout.cover && "max-h-full",
          // A card-sized window gets its rounded shape (and shadow) from the window itself.
          layout.cover && "shadow-2xl",
        )}
      >
        <div ref={contentRef} className="flex flex-col gap-3">
          <header
            className="flex cursor-grab items-start gap-2 active:cursor-grabbing"
            title={t("overlay.dragHint")}
            data-testid="drag-handle"
            {...dragHandlers}
          >
            <div className="min-w-0 flex-1">
              {item ? <ItemHeader item={item} /> : <h1 className="text-base font-semibold text-brand">Divvy</h1>}
            </div>
            <IconButton label={t("overlay.openSettings")} onClick={() => void command(commands.openSettings())}>
              <GearIcon />
            </IconButton>
            <IconButton
              label={pinned ? t("overlay.unpin") : t("overlay.pin")}
              pressed={pinned}
              onClick={() => void togglePin()}
            >
              <PinIcon filled={pinned} />
            </IconButton>
            <IconButton label={t("overlay.close")} onClick={hide}>
              <CloseIcon />
            </IconButton>
          </header>
          {item && <ItemLinks item={item} />}
          {sections.map((section) =>
            section === "price_check" ? (
              <Fragment key={section}>{priceCheck}</Fragment>
            ) : (
              item && <BuildCompare key={section} item={item} asked={sections.length === 1} />
            ),
          )}
        </div>
      </article>
      <ResizeGrip cardRef={articleRef} side={side} size={size} onResize={setLive} onCommit={commitSize} />
    </div>
  );

  // Over the game the window is a dimmed backdrop and a click on it closes the panel. The card
  // stays at the same place in the tree in both layouts (the wrapper is `display: contents`
  // otherwise), so it is never remounted and its size observers keep watching it.
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: backdrop click-to-close; Esc is the keyboard path.
    <div
      data-testid={layout.cover ? "overlay-backdrop" : undefined}
      className={layout.cover ? "fixed inset-0" : "contents"}
      style={backdrop ? { background: `rgb(0 0 0 / ${settings?.overlay.backdrop_dim ?? 0.6})` } : undefined}
      onMouseDown={(e) => {
        if (backdrop && e.target === e.currentTarget) hide();
      }}
    >
      {card}
    </div>
  );
}

/** Card padding and border around its content (px). */
const CARD_CHROME = 12 * 2 + 2;
/** Position plus a height cap, so a card taller than the screen (or its maximum height) scrolls
 * inside itself. */
function coverCardStyle(layout: OverlayLayout, width: number, maxHeight = Number.POSITIVE_INFINITY) {
  const pos = cardPosition(layout, width);
  return {
    ...pos,
    display: "flex",
    flexDirection: "column" as const,
    maxHeight: Math.min(maxHeight, Math.max(120, window.innerHeight - pos.top - EDGE)),
  };
}

/**
 * The panel size: the saved settings, or the grip's live size while it is dragged and until the
 * saved settings change (to the size it saved).
 */
function usePanelSize() {
  const settings = useSettingsQuery().data;
  const command = useCommand();
  const width = settings?.overlay.width ?? PANEL_WIDTH.default;
  const maxHeight = settings?.overlay.max_height ?? 0;
  const saved = `${width}:${maxHeight}`;
  const [live, setLiveFor] = useState<{ size: PanelSize; saved: string } | null>(null);
  const setLive = (size: PanelSize | null) => setLiveFor(size && { size, saved });
  const commit = (next: PanelSize) => {
    if (!settings) return setLive(null);
    setLive(next);
    void command(
      commands.saveSettings({
        ...settings,
        overlay: { ...settings.overlay, width: next.width, max_height: next.maxHeight },
      }),
    ).then((res) => {
      if (res.status === "error") setLive(null);
    });
  };
  return { size: live?.saved === saved ? live.size : { width, maxHeight }, setLive, commit };
}

/** Stacked results move to the overflow side for items with more stats than this. */
const AUTO_SIDE_STATS = 6;

function useOverlayLayout(): OverlayLayout {
  const [layout, setLayout] = useState<OverlayLayout>({ cover: false, clear: false, x: 0, y: 0 });
  useEffect(() => {
    let live = true;
    void commands.getOverlayLayout().then((l) => {
      if (live) setLayout(l);
    });
    return () => {
      live = false;
    };
  }, []);
  useBackendEvent(events.overlayLayout, setLayout);
  return layout;
}

/**
 * Drag the card by its header. The phase and the pointer's position in the window are sent: the
 * backend reads the real cursor where it can (Wayland-native it keeps the grabbed spot under the
 * pointer instead) and moves the window (card-sized) or the card inside the covering window
 * (layout events), and remembers the spot on release for `Position: Last`. Buttons and fields in
 * the header keep working.
 *
 * Calls go one at a time, and a move only once the previous one has been drawn, with the latest
 * position: a window moved under the pointer reports positions relative to where it was until the
 * compositor has moved it, so sending every one would apply the same motion twice and wobble.
 */
function useCardDrag() {
  const draggingRef = useRef<number | null>(null);
  const queueRef = useRef<Promise<unknown>>(Promise.resolve());
  const latestRef = useRef<{ x: number; y: number } | null>(null);
  const enqueue = (call: () => Promise<unknown>) => {
    queueRef.current = queueRef.current.then(call, call);
  };
  const send = (phase: "start" | "end", e: React.PointerEvent<HTMLElement>) => {
    const { clientX: x, clientY: y } = e;
    enqueue(() => commands.dragCard(phase, x, y));
  };
  const move = (e: React.PointerEvent<HTMLElement>) => {
    const queued = latestRef.current !== null;
    latestRef.current = { x: e.clientX, y: e.clientY };
    if (queued) return;
    enqueue(async () => {
      await nextFrame();
      const p = latestRef.current;
      latestRef.current = null;
      if (p) await commands.dragCard("move", p.x, p.y);
    });
  };
  return {
    onPointerDown: (e: React.PointerEvent<HTMLElement>) => {
      if (e.button !== 0 || (e.target as HTMLElement).closest("button, input, select, a, [role=combobox]")) return;
      draggingRef.current = e.pointerId;
      e.currentTarget.setPointerCapture?.(e.pointerId);
      e.preventDefault();
      send("start", e);
    },
    onPointerMove: (e: React.PointerEvent<HTMLElement>) => {
      if (draggingRef.current === e.pointerId) move(e);
    },
    onPointerUp: (e: React.PointerEvent<HTMLElement>) => {
      if (draggingRef.current !== e.pointerId) return;
      draggingRef.current = null;
      e.currentTarget.releasePointerCapture?.(e.pointerId);
      send("end", e);
    },
  };
}

/**
 * Reports the card's box in a covering window (CSS px) whenever it moves or resizes: a clear
 * covering window (Wayland-native, pinned) takes input only there, and a drag starts from it.
 */
function useCardRegion(ref: React.RefObject<HTMLElement | null>, layout: OverlayLayout) {
  useEffect(() => {
    const el = ref.current;
    if (!layout.cover || !el) return;
    let last = "";
    const report = () => {
      const r = el.getBoundingClientRect();
      const box = `${r.left},${r.top},${r.width},${r.height}`;
      if (box === last) return;
      last = box;
      void commands.cardRegion(r.left, r.top, r.width, r.height);
    };
    report();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(report);
    observer?.observe(el);
    window.addEventListener("resize", report);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", report);
    };
  }, [ref, layout]);
}

/**
 * A clear covering window (Wayland-native, pinned) takes no keyboard, so hovering the card leaves
 * the game's keys alone: it asks for the keyboard when a field is pressed, to type in it, and gives
 * it back when the pointer leaves the card.
 */
function useCardKeyboard(clear: boolean) {
  const heldRef = useRef(false);
  return {
    onPointerDown: (e: React.PointerEvent<HTMLElement>) => {
      if (!clear || heldRef.current) return;
      if (!(e.target as HTMLElement).closest("input, select, textarea, [role=combobox]")) return;
      heldRef.current = true;
      void commands.cardKeyboard(true);
    },
    onPointerLeave: () => {
      if (!heldRef.current) return;
      heldRef.current = false;
      void commands.cardKeyboard(false);
    },
  };
}

/** Resolves once the next frame has been drawn. */
function nextFrame(): Promise<void> {
  return new Promise((resolve) => requestAnimationFrame(() => resolve()));
}

/** Unidentified unique: search the unidentified base, or one of the uniques it can be. */
function UniquePicker({ filters, onPick }: { filters: FilterSet_Serialize; onPick: (f: FilterSet_Serialize) => void }) {
  const { t } = useTranslation();
  const pick = (name: string | null) => {
    useOverlayStore.getState().pickUnique(name);
    const next = useOverlayStore.getState().filters;
    if (next) onPick(next);
  };
  const chip = (label: string, active: boolean, name: string | null) => (
    <button
      key={label}
      type="button"
      aria-pressed={active}
      onClick={() => pick(name)}
      className={cx(
        "rounded-full border px-2 py-0.5 text-xs outline-none focus-visible:ring-2 focus-visible:ring-accent",
        active
          ? "border-accent-fill/50 bg-accent-fill/10 text-highlight-fg"
          : "border-line-strong text-muted hover:text-fg",
      )}
    >
      {label}
    </button>
  );
  return (
    // biome-ignore lint/a11y/useSemanticElements: a labelled row of chips; a fieldset needs a legend and resets.
    <div className="flex flex-col gap-1.5" role="group" aria-label={t("overlay.possibleUniques")}>
      <span className="text-[11px] font-semibold tracking-wider text-muted uppercase">
        {t("overlay.possibleUniques")}
      </span>
      <div className="flex flex-wrap gap-1.5" data-testid="unique-candidates">
        {chip(t("overlay.unidentifiedBase"), filters.name === null, null)}
        {filters.unique_candidates.map((n) => chip(n, filters.name === n, n))}
      </div>
    </div>
  );
}

function Toolbar({ filters }: { filters: FilterSet_Serialize }) {
  const { t } = useTranslation();
  const leagues = useLeagues();
  const setStatus = useOverlayStore((s) => s.setStatus);
  const setLeague = useOverlayStore((s) => s.setLeague);
  const widen = useOverlayStore((s) => s.widen);

  const leagueOptions = (leagues.data ?? []).map((l) => ({ value: l.id, label: l.text ?? l.id }));
  if (!leagueOptions.some((o) => o.value === filters.league)) {
    leagueOptions.unshift({ value: filters.league, label: filters.league });
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-end gap-2">
        <SelectField
          className="min-w-0 flex-1"
          label={t("overlay.league")}
          value={filters.league}
          onChange={setLeague}
          options={leagueOptions}
        />
        <div className="flex w-20 flex-col gap-1">
          <span className="text-xs text-muted" aria-hidden="true">
            {t("overlay.widen")}
          </span>
          <NumberInput
            label={t("overlay.widenAria")}
            value={filters.widen_pct}
            min={0}
            max={100}
            step={5}
            onChange={(v) => widen(v ?? 0)}
          />
        </div>
      </div>
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs text-muted">{t("overlay.status")}</span>
        <Segmented<OnlineStatus>
          label={t("overlay.status")}
          value={filters.status}
          onChange={setStatus}
          options={[
            { value: "securable", label: t("status.securable") },
            { value: "online", label: t("status.online") },
            { value: "any", label: t("status.any") },
          ]}
        />
      </div>
    </div>
  );
}
