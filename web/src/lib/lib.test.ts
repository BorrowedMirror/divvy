import { describe, expect, test } from "vitest";

import i18n from "@i18n/index";
import {
  UNBOUND,
  captureChord,
  formatChord,
  hotkeyChord,
  isFunctionKey,
  keyLabel,
  sameChord,
  windowHotkey,
} from "@lib/chord";
import { activeLocale, ageOf, formatAge, formatAmount, formatDateTime, formatPrice } from "@lib/format";
import { IpcFailure, toIpcError, unwrap } from "@lib/ipc";
import { rewiden, rewidenStat, widenValue } from "@lib/rewiden";
import { looksLikeEmail, validateSettings } from "@lib/validate";
import type { HotkeySettings } from "@src/bindings";
import { filterSet, settings } from "@test/fixtures";

const key = (code: string, mods: Partial<Record<"ctrlKey" | "altKey" | "shiftKey" | "metaKey", boolean>> = {}) => ({
  code,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  metaKey: false,
  ...mods,
});

describe("rewiden", () => {
  test("integer values floor after widening", () => {
    expect(widenValue([100], 10)).toBe(90);
    expect(widenValue([85], 10)).toBe(76); // 76.5 -> 76
    expect(widenValue([85], 0)).toBe(85);
  });

  test("averages multi-value stats and ignores nulls", () => {
    expect(widenValue([10, null, 20], 10)).toBe(13); // mean 15 -> 13.5 -> 13
  });

  test("fractional values keep two decimals", () => {
    expect(widenValue([1.55], 10)).toBe(1.39);
  });

  test("negative values widen away from zero", () => {
    expect(widenValue([-20], 10)).toBe(-22);
  });

  test("clamps pct and handles empty values", () => {
    expect(widenValue([50], 150)).toBe(0);
    expect(widenValue([50], -5)).toBe(50);
    expect(widenValue([], 10)).toBeNull();
    expect(widenValue([null], 10)).toBeNull();
  });

  test("rewiden updates every stat min and widen_pct, clears max, keeps enabled", () => {
    const f = filterSet();
    const out = rewiden(f, 20);
    expect(out.widen_pct).toBe(20);
    expect(out.stats.map((s) => s.min)).toEqual([68, 25]);
    expect(out.stats.map((s) => s.enabled)).toEqual([true, false]);
    expect(out.stats[0]?.max).toBeNull();
    expect(f.stats[0]?.min).toBe(76); // pure
  });

  test("rewidenStat leaves stats without values alone", () => {
    const s = {
      stat_id: "x",
      alt_stat_ids: [],
      text: "x",
      enabled: true,
      min: 3,
      max: null,
      item_values: [],
      tiers: [],
    };
    expect(rewidenStat(s, 10)).toBe(s);
  });

  test("reduced (negative) stats get an upper bound instead", () => {
    const s = {
      stat_id: "x",
      alt_stat_ids: [],
      text: "30% reduced Attribute Requirements",
      enabled: true,
      min: -33,
      max: null,
      item_values: [-30],
      tiers: [],
    };
    expect(rewidenStat(s, 10)).toMatchObject({ min: null, max: -27 });
    expect(rewidenStat(s, 0)).toMatchObject({ min: null, max: -30 });
  });

  test("rewidenStat clears an explicit max and never exceeds the value", () => {
    const s = {
      stat_id: "x",
      alt_stat_ids: [],
      text: "x",
      enabled: true,
      min: 1,
      max: 50,
      item_values: [5.5],
      tiers: [],
    };
    expect(rewidenStat(s, 10)).toMatchObject({ min: 4.95, max: null });
    expect(widenValue([3, 4], 0)).toBe(3.5);
  });
});

describe("window hotkeys", () => {
  const hotkeys = {
    item_summary: { modifiers: ["ctrl"], key: "KeyD" },
    item_summary_pinned: null,
    price_check: { modifiers: ["ctrl"], key: "KeyP" },
    price_check_pinned: null,
    compare_build: { modifiers: ["ctrl"], key: "KeyB" },
    compare_build_pinned: null,
    pinned_modifier: "alt",
    open_settings: { modifiers: ["ctrl"], key: "Space" },
    open_trade: { modifiers: [], key: "" },
    advanced_copy: false,
  } satisfies HotkeySettings;
  const shipped = { hotkeys, pob: settings().pob };

  test("match the chord exactly", () => {
    expect(windowHotkey(key("Space", { ctrlKey: true }), shipped)).toBe("open_settings");
    expect(windowHotkey(key("KeyD", { ctrlKey: true, altKey: true }), shipped)).toBe("item_summary_pinned");
    expect(windowHotkey(key("Space", { ctrlKey: true, shiftKey: true }), shipped)).toBeNull();
    expect(windowHotkey(key("Space"), shipped)).toBeNull();
  });

  test("a pinned hotkey follows the shared key unless it has its own", () => {
    const alt = key("KeyD", { ctrlKey: true, altKey: true });
    const own = { ...hotkeys, item_summary_pinned: { modifiers: [], key: "F6" } };
    expect(windowHotkey(key("F6"), { ...shipped, hotkeys: own })).toBe("item_summary_pinned");
    expect(windowHotkey(alt, { ...shipped, hotkeys: own })).toBeNull();
    expect(windowHotkey(alt, { ...shipped, hotkeys: { ...hotkeys, item_summary_pinned: UNBOUND } })).toBeNull();
    expect(windowHotkey(alt, { ...shipped, hotkeys: { ...hotkeys, pinned_modifier: "off" } })).toBeNull();
    const shift = { ...shipped, hotkeys: { ...hotkeys, pinned_modifier: "shift" as const } };
    expect(windowHotkey(key("KeyD", { ctrlKey: true, shiftKey: true }), shift)).toBe("item_summary_pinned");
  });

  test("a pinned hotkey has no chord when its hotkey is unset or uses the shared key", () => {
    expect(hotkeyChord({ ...hotkeys, item_summary: UNBOUND }, "item_summary_pinned")).toEqual(UNBOUND);
    const alt = { modifiers: ["alt" as const], key: "KeyD" };
    expect(hotkeyChord({ ...hotkeys, item_summary: alt }, "item_summary_pinned")).toEqual(UNBOUND);
    expect(hotkeyChord({ ...hotkeys, item_summary: { modifiers: [], key: "F4" } }, "item_summary_pinned")).toEqual(
      UNBOUND,
    );
  });

  test("the compare hotkeys count only while PoB Redux is on", () => {
    const pobOn = { hotkeys, pob: { ...shipped.pob, enabled: true } };
    const press = key("KeyB", { ctrlKey: true });
    const pinned = key("KeyB", { ctrlKey: true, altKey: true });
    expect(windowHotkey(press, shipped)).toBeNull();
    expect(windowHotkey(pinned, shipped)).toBeNull();
    expect(windowHotkey(press, pobOn)).toBe("compare_build");
    expect(windowHotkey(pinned, pobOn)).toBe("compare_build_pinned");

    const s = { ...settings(), hotkeys: { ...hotkeys, open_settings: hotkeys.compare_build } };
    expect(validateSettings(s)).toEqual({});
    const on = { ...s, pob: { ...s.pob, enabled: true } };
    expect(validateSettings(on)).toEqual({ "hotkeys.open_settings": "validation.hotkeyClash" });
  });
});

describe("chord capture", () => {
  test("modifier-only presses are pending", () => {
    expect(captureChord(key("ControlLeft", { ctrlKey: true }))).toEqual({ kind: "pending" });
    expect(captureChord(key(""))).toEqual({ kind: "pending" });
  });

  test("builds chord with W3C code and ordered modifiers", () => {
    expect(captureChord(key("KeyD", { ctrlKey: true, shiftKey: true }))).toEqual({
      kind: "chord",
      chord: { modifiers: ["ctrl", "shift"], key: "KeyD" },
    });
    expect(captureChord(key("KeyA", { altKey: true, metaKey: true }))).toEqual({
      kind: "chord",
      chord: { modifiers: ["alt", "meta"], key: "KeyA" },
    });
  });

  test("bare Escape cancels, bare letters need a modifier, F-keys are fine alone", () => {
    expect(captureChord(key("Escape"))).toEqual({ kind: "cancel" });
    expect(captureChord(key("KeyD"))).toEqual({ kind: "needs_modifier", key: "KeyD" });
    expect(captureChord(key("F5"))).toEqual({ kind: "chord", chord: { modifiers: [], key: "F5" } });
  });

  test("function key detection", () => {
    expect(isFunctionKey("F1")).toBe(true);
    expect(isFunctionKey("F24")).toBe(true);
    expect(isFunctionKey("F25")).toBe(false);
    expect(isFunctionKey("KeyF")).toBe(false);
  });

  test("formatting", () => {
    expect(formatChord({ modifiers: ["shift", "ctrl"], key: "KeyD" })).toBe("Ctrl+Shift+D");
    expect(formatChord({ modifiers: ["meta"], key: "Digit1" })).toBe("Meta+1");
    expect(keyLabel("Numpad5")).toBe("Num5");
    expect(keyLabel("ArrowUp")).toBe("Up");
    expect(keyLabel("F10")).toBe("F10");
  });

  test("sameChord ignores modifier order", () => {
    expect(sameChord({ modifiers: ["ctrl", "alt"], key: "KeyD" }, { modifiers: ["alt", "ctrl"], key: "KeyD" })).toBe(
      true,
    );
    expect(sameChord({ modifiers: ["ctrl"], key: "KeyD" }, { modifiers: ["ctrl", "alt"], key: "KeyD" })).toBe(false);
    expect(sameChord({ modifiers: ["ctrl"], key: "KeyD" }, { modifiers: ["ctrl"], key: "KeyE" })).toBe(false);
    expect(sameChord({ modifiers: ["ctrl"], key: "KeyD" }, { modifiers: ["alt"], key: "KeyD" })).toBe(false);
  });
});

describe("unbound chords", () => {
  test("never clash and are recognised", async () => {
    const { UNBOUND, isUnbound, sameChord } = await import("@lib/chord");
    expect(isUnbound(UNBOUND)).toBe(true);
    expect(isUnbound({ modifiers: ["ctrl"], key: "KeyD" })).toBe(false);
    expect(sameChord(UNBOUND, { modifiers: [], key: "" })).toBe(false);
  });
});

describe("format", () => {
  test("amounts and prices", () => {
    expect(formatAmount(null, "en")).toBe("?");
    expect(formatAmount(2.756, "en")).toBe("2.76");
    expect(formatAmount(1234.56, "en")).toBe("1,234.6");
    expect(formatPrice(null, "en", (c) => c)).toBe("—");
    expect(formatPrice({ amount: 3, currency: "divine" }, "en", () => "div")).toBe("3 div");
  });

  test("ages", () => {
    const now = Date.parse("2026-11-05T12:00:00Z");
    expect(ageOf(null, now)).toBeNull();
    expect(ageOf("garbage", now)).toBeNull();
    expect(ageOf("2026-11-05T11:59:40Z", now)).toEqual({ unit: "now", count: 0 });
    expect(ageOf("2026-11-05T11:15:00Z", now)).toEqual({ unit: "minutes", count: 45 });
    expect(ageOf("2026-11-05T07:00:00Z", now)).toEqual({ unit: "hours", count: 5 });
    expect(ageOf("2026-11-02T12:00:00Z", now)).toEqual({ unit: "days", count: 3 });
  });

  test("localised ages and dates", () => {
    expect(formatAge({ unit: "now", count: 0 }, "en")).toBeNull();
    expect(formatAge({ unit: "minutes", count: 10 }, "en")).toBe("10m ago");
    expect(formatAge({ unit: "days", count: 1 }, "en")).toBe("1d ago");
    expect(formatAge({ unit: "hours", count: 3 }, "ja")).toBe("3時間前");
    expect(formatDateTime(null, "en")).toBeNull();
    expect(formatDateTime("garbage", "en")).toBeNull();
    expect(formatDateTime("2026-11-05T12:00:00Z", "en")).toMatch(/Nov 5, 2026/);
  });

  test("defaults follow the active i18n language", async () => {
    await i18n.changeLanguage("de");
    try {
      expect(activeLocale()).toBe("de");
      expect(formatAmount(1234.56)).toBe("1.234,6");
      expect(formatPrice({ amount: 2.5, currency: "divine" })).toBe("2,5 divine");
      expect(formatAge({ unit: "minutes", count: 10 })).toBe(
        new Intl.RelativeTimeFormat("de", { style: "narrow" }).format(-10, "minute"),
      );
      expect(formatDateTime("2026-11-05T12:00:00Z")).toMatch(/2026/);
    } finally {
      await i18n.changeLanguage("en");
    }
    expect(formatAmount(1234.56)).toBe("1,234.6");
  });
});

describe("ipc helpers", () => {
  test("unwrap returns data or throws IpcFailure", () => {
    expect(unwrap({ status: "ok", data: 5 })).toBe(5);
    const err = { kind: "rate_limited", message: "slow down", retry_after_ms: 3000 };
    expect(() => unwrap({ status: "error", error: err })).toThrow(IpcFailure);
    try {
      unwrap({ status: "error", error: err });
    } catch (e) {
      expect(toIpcError(e)).toEqual(err);
    }
  });

  test("toIpcError normalises anything", () => {
    expect(toIpcError(new Error("x"))).toEqual({ kind: "internal", message: "x", retry_after_ms: null });
    expect(toIpcError({ kind: "trade", message: "y" })).toEqual({ kind: "trade", message: "y", retry_after_ms: null });
    expect(toIpcError("z")).toEqual({ kind: "internal", message: "z", retry_after_ms: null });
  });
});

describe("validateSettings", () => {
  test("defaults are valid", () => {
    expect(validateSettings(settings())).toEqual({});
  });

  test("flags every invalid field", () => {
    const s = settings();
    const bad = {
      ...s,
      league: { auto_detect: false, league: null },
      trade: { ...s.trade, widen_pct: 150, contact: "not-an-email", poesessid: "abc-123" },
      overlay: { ...s.overlay, auto_hide_ms: 10_001, opacity: 0.05 },
      hotkeys: { ...s.hotkeys, open_settings: { modifiers: ["ctrl" as const], key: "KeyD" } },
    };
    expect(validateSettings(bad)).toEqual({
      "trade.widen_pct": "validation.widen",
      "trade.contact": "validation.email",
      "trade.poesessid": "validation.poesessid",
      "league.league": "validation.league",
      "overlay.auto_hide_ms": "validation.autoHide",
      "overlay.opacity": "validation.opacity",
      "hotkeys.open_settings": "validation.hotkeyClash",
    });
  });

  test("null numeric fields are rejected (the backend has no null numbers)", () => {
    const s = settings();
    expect(
      validateSettings({ ...s, trade: { ...s.trade, widen_pct: null }, overlay: { ...s.overlay, opacity: null } }),
    ).toEqual({ "trade.widen_pct": "validation.widen", "overlay.opacity": "validation.opacity" });
  });

  test("range bounds are inclusive", () => {
    const s = settings();
    expect(
      validateSettings({
        ...s,
        trade: { ...s.trade, widen_pct: 100, contact: "a@b.co", poesessid: "Abc123" },
        overlay: { ...s.overlay, opacity: 0.1, auto_hide_ms: 10_000 },
      }),
    ).toEqual({});
    expect(validateSettings({ ...s, overlay: { ...s.overlay, auto_hide_ms: 1.5 } })).toHaveProperty([
      "overlay.auto_hide_ms",
    ]);
  });

  test("panel width and maximum height mirror the backend limits", () => {
    const s = settings();
    expect(validateSettings({ ...s, overlay: { ...s.overlay, width: 360, max_height: 0 } })).toEqual({});
    expect(validateSettings({ ...s, overlay: { ...s.overlay, width: 960, max_height: 200 } })).toEqual({});
    expect(validateSettings({ ...s, overlay: { ...s.overlay, width: 1000, max_height: 100 } })).toEqual({
      "overlay.width": "validation.panelWidth",
      "overlay.max_height": "validation.panelMaxHeight",
    });
  });

  test("e-mail check mirrors looks_like_email", () => {
    expect(looksLikeEmail("me@example.com")).toBe(true);
    expect(looksLikeEmail("a+b@x.y.z")).toBe(true);
    for (const bad of [
      "",
      "@x.y",
      "a@b",
      "a@b.",
      "a@.b",
      "a@b@c.d",
      "a b@c.d",
      "a;b@c.d",
      "a@(b).c",
      "ü@b.c",
      "<a>@b.c",
    ]) {
      expect(looksLikeEmail(bad)).toBe(false);
    }
  });
});
