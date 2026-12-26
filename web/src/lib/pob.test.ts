import { expect, test } from "vitest";

import en from "@i18n/locales/en/translation.json";
import { STAT_GROUPS, formatChange } from "@lib/pob";

test("every stat the comparison shows is in one group and has a name", () => {
  const stats = STAT_GROUPS.flat();
  expect(new Set(stats).size).toBe(stats.length);
  expect([...stats].sort()).toEqual(Object.keys(en.pob.stat).sort());
});

test.each([
  ["Life", 1106, 2346.4, "+1,240"],
  ["FireResist", 29, -15, "-44%"],
  ["EffectiveMovementSpeedMod", 1, 1.3, "+30%"],
  ["Mana", 100, 100.4, null],
  ["Mana", 100, 99.6, null],
  ["Life", null, 85, "+85"],
  ["Life", 85, null, "-85"],
])("formatChange %s %d to %d", (stat, from, to, text) => {
  expect(formatChange({ stat, from, to })).toBe(text);
});
