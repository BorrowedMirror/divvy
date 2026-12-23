import type { KeyboardEvent, ReactNode } from "react";
import { useState } from "react";

import { useTranslation } from "react-i18next";

import { CloseIcon, PinIcon } from "@components/icons";
import { type NamedHotkey, UNBOUND, captureChord, formatChord, isUnbound, sameChord } from "@lib/chord";
import { cx } from "@lib/cx";
import type { Chord, HotkeyAction } from "@src/bindings";
import { commands } from "@src/bindings";

type Recorder = {
  action: HotkeyAction;
  chord: Chord;
  /** Chords bound to the other actions, to reject clashes before asking the backend. */
  others: Chord[];
  onBound: (chord: Chord) => void;
  error?: string;
  /** Only edit the draft (saved with the Save button) instead of rebinding right away. */
  draft?: boolean;
};

function useRecorder({ action, others, onBound, error, draft }: Recorder) {
  const { t } = useTranslation();
  const [recording, setRecording] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const onKeyDown = async (e: KeyboardEvent<HTMLButtonElement>) => {
    if (!recording) return;
    e.preventDefault();
    e.stopPropagation();
    const res = captureChord(e);
    switch (res.kind) {
      case "pending":
        return;
      case "cancel":
        setRecording(false);
        setMessage(null);
        return;
      case "needs_modifier":
        setMessage(t("hotkeys.needsModifier"));
        return;
      case "chord": {
        setRecording(false);
        if (others.some((o) => sameChord(o, res.chord))) {
          setMessage(t("validation.hotkeyClash"));
          return;
        }
        await bind(res.chord);
      }
    }
  };

  const bind = async (next: Chord) => {
    if (draft) {
      setMessage(null);
      onBound(next);
      return;
    }
    setBusy(true);
    const out = await commands.rebindHotkey(action, next);
    setBusy(false);
    if (out.status === "ok") {
      setMessage(null);
      onBound(next);
    } else {
      setMessage(t("hotkeys.rebindFailed", { message: out.error.message }));
    }
  };

  return {
    recording,
    busy,
    clear: () => void bind(UNBOUND),
    shown: message ?? (error ? t(error) : null),
    button: {
      type: "button" as const,
      "aria-pressed": recording,
      disabled: busy,
      onClick: () => {
        setRecording((r) => !r);
        setMessage(null);
      },
      onKeyDown: (e: KeyboardEvent<HTMLButtonElement>) => void onKeyDown(e),
      onBlur: () => setRecording(false),
    },
  };
}

type Props = Recorder & {
  /** Shown name (default: the action's translated name). */
  label?: string;
  /** DOM id stem (default: the action name). */
  id?: string;
  className?: string;
  /** Shown before the key, on the same line. */
  children?: ReactNode;
};

export function HotkeyRecorder({ label: labelProp, id, className = "py-1.5", children, ...rest }: Props) {
  const { t } = useTranslation();
  const { recording, busy, clear, shown, button } = useRecorder(rest);
  const { action, chord, draft } = rest;
  const stem = id ?? (typeof action === "string" ? action : JSON.stringify(action).replace(/\W+/g, "-"));
  const label = labelProp ?? t(`hotkeys.${typeof action === "string" ? action : "price_check"}`);
  const msgId = `hotkey-${stem}-msg`;
  const unbound = isUnbound(chord);

  return (
    <div className={cx("flex flex-col gap-1", className)}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className={cx("min-w-0 flex-1 text-sm", !draft && "font-medium")} id={`hotkey-${stem}-label`}>
          {label}
        </span>
        {children}
        <span className="flex items-center gap-1">
          <button
            {...button}
            aria-labelledby={`hotkey-${stem}-label hotkey-${stem}-btn`}
            id={`hotkey-${stem}-btn`}
            aria-describedby={shown ? msgId : undefined}
            className={cx(
              "min-w-36 rounded-md border px-3 py-1.5 font-mono text-sm",
              "outline-none focus-visible:ring-2 focus-visible:ring-accent",
              recording ? "animate-pulse border-accent bg-accent/10 text-accent" : "border-line-strong bg-bg",
            )}
          >
            {recording ? t("hotkeys.pressKeys") : unbound ? t("hotkeys.notSet") : formatChord(chord)}
          </button>
          <button
            type="button"
            aria-label={t("hotkeys.clearAria", { action: label })}
            disabled={busy || unbound}
            onClick={clear}
            className={cx(
              "rounded-md px-2 py-1.5 text-xs text-muted hover:text-fg disabled:cursor-not-allowed disabled:opacity-40",
              "outline-none focus-visible:ring-2 focus-visible:ring-accent",
            )}
          >
            {t("hotkeys.clear")}
          </button>
        </span>
      </div>
      {shown && (
        <p id={msgId} className="text-xs text-bad" role="alert">
          {shown}
        </p>
      )}
    </div>
  );
}

/** The pinned variant of a hotkey, as a pill in its row; muted while it follows the shared key. */
export function PinnedRecorder({ follows, ...rest }: Recorder & { action: NamedHotkey; follows: boolean }) {
  const { t } = useTranslation();
  const { recording, busy, clear, shown, button } = useRecorder(rest);
  const { action, chord } = rest;
  const label = t(`hotkeys.${action}`);
  const msgId = `hotkey-${action}-msg`;
  const unbound = isUnbound(chord);
  const focus = "rounded outline-none focus-visible:ring-2 focus-visible:ring-accent";

  return (
    <>
      <span
        className={cx(
          "inline-flex min-w-34 items-center justify-center gap-1.5 rounded-full border px-2.5 text-xs [&_svg]:size-3",
          recording
            ? "animate-pulse border-accent bg-accent/10 text-accent"
            : unbound
              ? "border-dashed border-line-strong text-muted"
              : follows
                ? "border-line text-muted"
                : "border-line-strong",
        )}
      >
        <button
          {...button}
          aria-label={`${label} ${unbound ? t("hotkeys.notSet") : formatChord(chord)}`}
          aria-describedby={shown ? msgId : undefined}
          className={cx("flex items-center gap-1.5 py-1 hover:text-fg", focus)}
        >
          <PinIcon filled={!unbound} />
          {recording ? (
            t("hotkeys.pressKeys")
          ) : unbound ? (
            t("hotkeys.addPinned")
          ) : (
            <span className="font-mono">{formatChord(chord)}</span>
          )}
        </button>
        {!unbound && !recording && (
          <button
            type="button"
            aria-label={t("hotkeys.clearAria", { action: label })}
            disabled={busy}
            onClick={clear}
            className={cx("p-0.5 text-muted hover:text-fg", focus)}
          >
            <CloseIcon />
          </button>
        )}
      </span>
      {shown && (
        <p id={msgId} className="order-last basis-full text-xs text-bad" role="alert">
          {shown}
        </p>
      )}
    </>
  );
}
