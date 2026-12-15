import type { TFunction } from "i18next";

import type { Capabilities, Diagnostics_Serialize } from "@src/bindings";

export const CAPABILITY_KEYS = [
  "window_tracking",
  "overlay_always_on_top",
  "overlay_click_through",
  "global_hotkeys",
  "passive_hook",
  "keystroke_injection",
  "clipboard",
] as const satisfies readonly (keyof Capabilities)[];

/** Guidance paragraphs (i18n keys) for the permissions Divvy is missing. */
export function guidanceFor(d: Diagnostics_Serialize): string[] {
  const out: string[] = [];
  const missing = d.capabilities.missing_permissions;
  if (missing.includes("accessibility")) out.push("guidance.accessibility");
  if (missing.includes("screen_recording")) out.push("guidance.screenRecording");
  for (const p of missing) {
    if (p !== "accessibility" && p !== "screen_recording") out.push(`permission:${p}`);
  }
  return out;
}

/** Advice (i18n keys) on what the session limits: Wayland-native while something is missing, or
 * GNOME through XWayland. */
export function platformAdviceFor(d: Diagnostics_Serialize): string[] {
  const out: string[] = [];
  if (d.backend === "wayland" && CAPABILITY_KEYS.some((k) => !d.capabilities[k])) out.push("guidance.wayland");
  if (d.gnome) out.push("guidance.gnome");
  return out;
}

export function buildReport(d: Diagnostics_Serialize, t: TFunction): string {
  const lines = [
    `Divvy ${d.version}`,
    `${t("diagnostics.os")}: ${d.os}`,
    `${t("diagnostics.backend")}: ${d.backend}`,
    `${t("diagnostics.dataVersion")}: ${d.data_version ?? "-"}`,
    `${t("diagnostics.league")}: ${d.league ?? "-"}`,
    `${t("diagnostics.settingsPath")}: ${d.settings_path ?? "-"}`,
    `${t("diagnostics.logPath")}: ${d.log_path ?? "-"}`,
    "",
    `${t("diagnostics.capabilities")}:`,
    ...CAPABILITY_KEYS.map((k) => `  [${d.capabilities[k] ? "x" : " "}] ${k}`),
    `${t("diagnostics.missingPermissions")}: ${d.capabilities.missing_permissions.join(", ") || "-"}`,
    ...d.capabilities.notes.map((n) => `  note: ${n}`),
    "",
    `${t("diagnostics.recentErrors")}:`,
    ...(d.recent_errors.length ? d.recent_errors.map((e) => `  ${e}`) : ["  -"]),
  ];
  return lines.join("\n");
}
