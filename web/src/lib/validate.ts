import { type NamedHotkey, hotkeyChord, needsPob, sameChord } from "@lib/chord";
import { validPanelMaxHeight, validPanelWidth } from "@lib/panelSize";
import type { Settings_Serialize } from "@src/bindings";

/** Field path -> i18n key of the validation message. */
export type ValidationErrors = Partial<Record<string, string>>;

export const HOTKEY_ACTIONS: NamedHotkey[] = [
  "item_summary",
  "item_summary_pinned",
  "price_check",
  "price_check_pinned",
  "compare_build",
  "compare_build_pinned",
  "open_settings",
  "open_trade",
];

/** The named hotkeys in use: comparing with the build needs PoB Redux turned on. */
export function namedHotkeys(s: Pick<Settings_Serialize, "pob">): NamedHotkey[] {
  return HOTKEY_ACTIONS.filter((a) => !needsPob(a) || s.pob.enabled);
}

/** Mirror of `looks_like_email` in crates/config: visible ASCII, no `;(),<>`, dotted domain. */
export function looksLikeEmail(s: string): boolean {
  const at = s.indexOf("@");
  if (at <= 0) return false;
  const domain = s.slice(at + 1);
  if (domain.includes("@")) return false;
  if (![...s].every((c) => c >= "!" && c <= "~" && !";(),<>".includes(c))) return false;
  const labels = domain.split(".");
  return labels.length >= 2 && labels.every((l) => l.length > 0);
}

/** Mirror of the poesessid rule in crates/config: ASCII letters and digits only. */
export function looksLikeSessionId(s: string): boolean {
  return /^[A-Za-z0-9]*$/.test(s);
}

const inRange = (v: number | null, lo: number, hi: number) => v !== null && Number.isFinite(v) && v >= lo && v <= hi;

/**
 * Client-side mirror of the backend's settings validation (`config.Validate`) so messages
 * appear inline; the backend stays authoritative. Numeric fields are plain numbers in the Go
 * settings, so `null` is invalid even though the generated bindings allow it.
 */
export function validateSettings(s: Settings_Serialize): ValidationErrors {
  const errors: ValidationErrors = {};
  if (!s.league.auto_detect && !s.league.league?.trim()) errors["league.league"] = "validation.league";
  const named = namedHotkeys(s);
  named.forEach((a, i) => {
    const clash = named.slice(0, i).find((b) => sameChord(hotkeyChord(s.hotkeys, a), hotkeyChord(s.hotkeys, b)));
    if (clash) errors[`hotkeys.${a}`] = "validation.hotkeyClash";
  });
  if (!inRange(s.trade.widen_pct, 0, 100)) errors["trade.widen_pct"] = "validation.widen";
  if (s.trade.contact !== null && !looksLikeEmail(s.trade.contact)) errors["trade.contact"] = "validation.email";
  if (s.trade.poesessid && !looksLikeSessionId(s.trade.poesessid)) errors["trade.poesessid"] = "validation.poesessid";
  if (!inRange(s.overlay.opacity, 0.1, 1)) errors["overlay.opacity"] = "validation.opacity";
  if (!validPanelWidth(s.overlay.width)) errors["overlay.width"] = "validation.panelWidth";
  if (!validPanelMaxHeight(s.overlay.max_height)) errors["overlay.max_height"] = "validation.panelMaxHeight";
  if (!Number.isInteger(s.pob.port) || !inRange(s.pob.port, 1024, 65_535)) errors["pob.port"] = "validation.pobPort";
  const ms = s.overlay.auto_hide_ms;
  if (!Number.isInteger(ms) || !inRange(ms, 0, 10_000)) errors["overlay.auto_hide_ms"] = "validation.autoHide";
  return errors;
}
