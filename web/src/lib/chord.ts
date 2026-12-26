import type { Chord, HotkeyAction, HotkeySettings, KeyModifier, Settings_Serialize } from "@src/bindings";

const MODIFIER_CODES = new Set([
  "ControlLeft",
  "ControlRight",
  "AltLeft",
  "AltRight",
  "ShiftLeft",
  "ShiftRight",
  "MetaLeft",
  "MetaRight",
  "OSLeft",
  "OSRight",
]);

export type ChordCapture =
  | { kind: "chord"; chord: Chord }
  /** Only modifiers held so far; keep listening. */
  | { kind: "pending" }
  | { kind: "cancel" }
  | { kind: "needs_modifier"; key: string };

type KeyLike = Pick<KeyboardEvent, "code" | "ctrlKey" | "altKey" | "shiftKey" | "metaKey">;

export function isFunctionKey(code: string): boolean {
  return /^F([1-9]|1\d|2[0-4])$/.test(code);
}

export function modifiersOf(e: KeyLike): KeyModifier[] {
  const mods: KeyModifier[] = [];
  if (e.ctrlKey) mods.push("ctrl");
  if (e.altKey) mods.push("alt");
  if (e.shiftKey) mods.push("shift");
  if (e.metaKey) mods.push("meta");
  return mods;
}

/** Interpret a keydown while recording a hotkey. Uses W3C `KeyboardEvent.code` names. */
export function captureChord(e: KeyLike): ChordCapture {
  if (!e.code || MODIFIER_CODES.has(e.code)) return { kind: "pending" };
  const modifiers = modifiersOf(e);
  if (e.code === "Escape" && modifiers.length === 0) return { kind: "cancel" };
  if (modifiers.length === 0 && !isFunctionKey(e.code)) return { kind: "needs_modifier", key: e.code };
  return { kind: "chord", chord: { modifiers, key: e.code } };
}

const MOD_ORDER: KeyModifier[] = ["ctrl", "alt", "shift", "meta"];
export const MOD_LABEL: Record<KeyModifier, string> = { ctrl: "Ctrl", alt: "Alt", shift: "Shift", meta: "Meta" };

export function keyLabel(code: string): string {
  const m = /^(?:Key|Digit)(.)$/.exec(code);
  if (m?.[1]) return m[1];
  if (code.startsWith("Numpad")) return `Num${code.slice(6)}`;
  if (code.startsWith("Arrow")) return code.slice(5);
  return code;
}

export function formatChord(chord: Chord): string {
  const mods = MOD_ORDER.filter((m) => chord.modifiers.includes(m)).map((m) => MOD_LABEL[m]);
  return [...mods, keyLabel(chord.key)].join("+");
}

/** A hotkey the user cleared ("Not set"); saved as an empty key so it never resets. */
export const UNBOUND: Chord = { modifiers: [], key: "" };

export function isUnbound(chord: Chord): boolean {
  return chord.key.trim() === "";
}

export function sameChord(a: Chord, b: Chord): boolean {
  if (isUnbound(a) || isUnbound(b)) return false;
  if (a.key !== b.key || a.modifiers.length !== b.modifiers.length) return false;
  return a.modifiers.every((m) => b.modifiers.includes(m));
}

/** The named hotkeys (chat commands and stash searches are numbered actions in their lists). */
export type NamedHotkey = Extract<HotkeyAction, string>;
type PinnedHotkey = Extract<NamedHotkey, `${string}_pinned`>;

const PINNED_OF = {
  item_summary_pinned: "item_summary",
  price_check_pinned: "price_check",
  compare_build_pinned: "compare_build",
} as const satisfies Record<PinnedHotkey, NamedHotkey>;

export function isPinned(action: NamedHotkey): action is PinnedHotkey {
  return action in PINNED_OF;
}

export function pinnedOf(action: NamedHotkey): PinnedHotkey | undefined {
  return (Object.keys(PINNED_OF) as PinnedHotkey[]).find((p) => PINNED_OF[p] === action);
}

/** The chord a pinned variant gets from `pinned_modifier` (`HotkeySettings.PinnedChord` in Go). */
export function followedChord(hotkeys: HotkeySettings, action: PinnedHotkey): Chord {
  const { modifiers, key } = hotkeys[PINNED_OF[action]];
  const mod = hotkeys.pinned_modifier;
  if (mod === "off" || key.trim() === "" || modifiers.includes(mod)) return UNBOUND;
  if (mod === "alt" && modifiers.length === 0 && key === "F4") return UNBOUND;
  return { modifiers: [...modifiers, mod], key };
}

/** The chord of a named hotkey; a pinned variant without its own follows `pinned_modifier`. */
export function hotkeyChord(hotkeys: HotkeySettings, action: NamedHotkey): Chord {
  return isPinned(action) ? (hotkeys[action] ?? followedChord(hotkeys, action)) : hotkeys[action];
}

const WINDOW_HOTKEYS = [
  "item_summary",
  "item_summary_pinned",
  "price_check",
  "price_check_pinned",
  "compare_build",
  "compare_build_pinned",
  "open_settings",
] as const;

/** The hotkeys that need PoB Redux turned on. */
export function needsPob(action: HotkeyAction): boolean {
  return action === "compare_build" || action === "compare_build_pinned";
}

/** The hotkey that opens or closes a Divvy window, if this keydown is one of them. */
export function windowHotkey(
  e: KeyLike,
  { hotkeys, pob }: Pick<Settings_Serialize, "hotkeys" | "pob">,
): HotkeyAction | null {
  const pressed = { modifiers: modifiersOf(e), key: e.code };
  return (
    WINDOW_HOTKEYS.find((a) => (!needsPob(a) || pob.enabled) && sameChord(hotkeyChord(hotkeys, a), pressed)) ?? null
  );
}
