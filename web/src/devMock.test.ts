import { expect, test, vi } from "vitest";

import { commands, events } from "@src/bindings";
import { installDevMock, previewPlatform } from "@src/devMock";
import {
  comparison,
  diagnostics,
  filterSet,
  itemCopied,
  leagues,
  pobBuilds,
  priceSummary,
  settings,
} from "@test/fixtures";

// The fixtures with the settings hotkey the app ships with and PoB Redux on, as the preview shows them.
function shipped() {
  const s = settings();
  return {
    ...s,
    hotkeys: { ...s.hotkeys, open_settings: { modifiers: ["ctrl" as const], key: "Space" } },
    pob: { ...s.pob, enabled: true },
  };
}

test("dev mock answers every command from fixtures", async () => {
  installDevMock("settings");
  expect(await commands.getSettings()).toEqual(shipped());
  const edited = { ...shipped(), ui: { ...settings().ui, theme: "light" as const } };
  expect(await commands.saveSettings(edited)).toEqual({ status: "ok", data: edited });
  expect(await commands.getSettings()).toEqual(edited);
  expect(await commands.getDiagnostics()).toEqual(diagnostics());
  expect(await commands.listLeagues()).toEqual({ status: "ok", data: leagues });
  expect(await commands.hideOverlay()).toEqual({ status: "ok", data: null });
  expect((await commands.recheckPermissions()).platform).toBe("macos");
  expect((await commands.getPermissions()).missing).toHaveLength(3);
  expect(await commands.getOverlayLayout()).toEqual({ cover: false, x: 0, y: 0 });
  const icons = await commands.currencyIcons();
  expect(icons.status === "ok" && icons.data.map((i) => i.id)).toEqual(["divine", "exalted", "chaos"]);
  expect(await commands.getOverlaySnapshot()).toBeNull();
});

test("dev mock takes the palette and theme from the hash", async () => {
  window.location.hash = "#/settings?palette=abyss&theme=light";
  installDevMock("settings");
  const s = await commands.getSettings();
  expect([s.ui.palette, s.ui.theme]).toEqual(["abyss", "light"]);
  window.location.hash = "";
});

test("dev mock picks its platform from the hash", async () => {
  expect(previewPlatform("#/diagnostics")).toBe("macos");
  expect(previewPlatform("#/diagnostics?platform=linux")).toBe("linux");
  expect(previewPlatform("#/onboarding?platform=windows")).toBe("windows");
  expect(previewPlatform("#/diagnostics?palette=abyss&platform=linux")).toBe("linux");
  installDevMock("diagnostics", "linux");
  const d = await commands.getDiagnostics();
  expect([d.os, d.backend, d.capabilities.keystroke_injection]).toEqual(["linux", "x11", true]);
  const p = await commands.getPermissions();
  expect([p.platform, p.missing]).toEqual(["x11", []]);
  installDevMock("diagnostics", "windows");
  expect((await commands.getDiagnostics()).backend).toBe("windows");
  expect((await commands.getPermissions()).platform).toBe("windows");
});

test("dev mock lets scripts send events", async () => {
  installDevMock("notice");
  const seen = vi.fn();
  await events.readyNotice.listen((e) => seen(e.payload));
  await window.divvyPreview?.emit("ready-notice", { duration_ms: 1000 });
  expect(seen).toHaveBeenCalledExactlyOnceWith({ duration_ms: 1000 });
});

test("dev mock hands the overlay its item when it catches up", async () => {
  installDevMock("overlay");
  expect(await commands.getOverlaySnapshot()).toEqual(itemCopied());
});

test("dev mock picks what the overlay shows from the hash", async () => {
  for (const [view, sections] of [
    ["summary", settings().summary.sections],
    ["build", ["compare_build"]],
  ] as const) {
    window.location.hash = `#/overlay?view=${view}`;
    installDevMock("overlay");
    expect(await commands.getOverlaySnapshot()).toMatchObject({ sections });
  }
  window.location.hash = "";
});

test("dev mock answers for PoB Redux", async () => {
  installDevMock("overlay");
  expect(await commands.compareBuild()).toEqual({ status: "ok", data: comparison() });
  expect(await commands.pobBuilds(7315)).toEqual({ status: "ok", data: pobBuilds() });
  expect(await commands.openPobBuild(7315, "/builds/New.xml", false)).toEqual({ status: "ok", data: true });
  expect(await commands.equipInPob("Helmet")).toEqual({ status: "ok", data: null });
});

test("dev mock resolves queries and emits an item on the overlay route", async () => {
  vi.useFakeTimers();
  try {
    installDevMock("overlay");
    const seen = vi.fn();
    await events.itemCopied.listen((e) => seen(e.payload));
    const pending = commands.queryPrice(filterSet());
    await vi.advanceTimersByTimeAsync(500);
    expect(await pending).toEqual({ status: "ok", data: priceSummary() });
    expect(seen).toHaveBeenCalledExactlyOnceWith(itemCopied());
  } finally {
    vi.useRealTimers();
  }
});

test("dev mock does not emit items outside the overlay", async () => {
  vi.useFakeTimers();
  try {
    installDevMock("diagnostics");
    const seen = vi.fn();
    await events.itemCopied.listen(seen);
    await vi.advanceTimersByTimeAsync(1000);
    expect(seen).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});
