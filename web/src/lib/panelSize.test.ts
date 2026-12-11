import { describe, expect, test } from "vitest";

import {
  cardWidth,
  clampPanelMaxHeight,
  clampPanelWidth,
  resizedPanel,
  validPanelMaxHeight,
  validPanelWidth,
} from "@lib/panelSize";

describe("panel size", () => {
  test("results beside the filters make two columns with a gap", () => {
    expect(cardWidth(420, false)).toBe(420);
    expect(cardWidth(420, true)).toBe(860);
    expect(cardWidth(600, true)).toBe(1220);
  });

  test.each([
    [359, false],
    [360, true],
    [960, true],
    [961, false],
    [420.5, false],
    [null, false],
  ])("width %s valid: %s", (w, ok) => {
    expect(validPanelWidth(w)).toBe(ok);
  });

  test.each([
    [0, true],
    [199, false],
    [200, true],
    [4000, true],
    [4001, false],
    [300.5, false],
    [null, false],
  ])("max height %s valid: %s", (h, ok) => {
    expect(validPanelMaxHeight(h)).toBe(ok);
  });

  test("clamps round to whole pixels within the limits", () => {
    expect(clampPanelWidth(100)).toBe(360);
    expect(clampPanelWidth(5000)).toBe(960);
    expect(clampPanelWidth(500.6)).toBe(501);
    expect(clampPanelMaxHeight(10)).toBe(200);
    expect(clampPanelMaxHeight(9000)).toBe(4000);
  });

  describe("resizedPanel", () => {
    const current = { width: 420, maxHeight: 0 };
    const start = { cardWidth: 420, cardHeight: 600, side: false };

    test("a diagonal drag sets both the width and the maximum height", () => {
      expect(resizedPanel(start, current, 100, -150, { x: true, y: true })).toEqual({ width: 520, maxHeight: 450 });
    });

    test("an axis that has not moved keeps the current value", () => {
      expect(resizedPanel(start, current, 100, 2, { x: true, y: false })).toEqual({ width: 520, maxHeight: 0 });
      expect(resizedPanel(start, current, 2, 100, { x: false, y: true })).toEqual({ width: 420, maxHeight: 700 });
    });

    test("with results beside the filters each column takes half the drag", () => {
      const side = { cardWidth: 860, cardHeight: 600, side: true };
      expect(resizedPanel(side, current, 100, 0, { x: true, y: false }).width).toBe(470);
    });

    test("stays within the limits", () => {
      expect(resizedPanel(start, current, -400, -1000, { x: true, y: true })).toEqual({ width: 360, maxHeight: 200 });
      expect(resizedPanel(start, current, 2000, 9000, { x: true, y: true })).toEqual({ width: 960, maxHeight: 4000 });
    });
  });
});
