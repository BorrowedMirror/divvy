import { describe, expect, test } from "vitest";

import { compareListing } from "@lib/listingMods";
import type { ListingMod_Serialize, StatFilter_Serialize } from "@src/bindings";

const mod = (text: string, stat_id: string, totals: string[] = []): ListingMod_Serialize => ({
  text,
  stat_id,
  totals,
  tiers: [],
  ranges: [],
});
const stat = (
  text: string,
  stat_id: string,
  item_values: number[],
  more: Partial<StatFilter_Serialize> = {},
): StatFilter_Serialize => ({
  stat_id,
  text,
  item_values,
  alt_stat_ids: [],
  enabled: false,
  min: null,
  max: null,
  tiers: [],
  ...more,
});
const delta = (m: ListingMod_Serialize, s: StatFilter_Serialize) => compareListing([m], [s]).rows[0]?.delta;

describe("compareListing", () => {
  test.each([
    ["+97 to maximum Life", "+85 to maximum Life", [85], 12],
    ["Adds 6 to 14 Fire Damage", "Adds 4 to 10 Fire Damage", [4, 10], 3],
    ["12% increased Attack Speed per 10 Dexterity", "8% increased Attack Speed per 10 Dexterity", [8], 4],
    ["35% reduced Attribute Requirements", "30% reduced Attribute Requirements", [-30], 5],
    ["-20% to all Elemental Resistances", "-15% to all Elemental Resistances", [-15], -5],
    ["1.25% of Damage Leeched as Life", "1.1% of Damage Leeched as Life", [1.1], 0.15],
    ["+1,250 to Accuracy Rating", "+250 to Accuracy Rating", [250], 1000],
    ["+85 to maximum Life", "+85 to maximum Life", [85], 0],
  ])("%s against %s", (theirs, mine, values, want) => {
    expect(delta(mod(theirs, "explicit.a"), stat(mine, "explicit.a", values))).toBe(want);
  });

  test("gives no difference for another wording, another stat or a stat without a number", () => {
    const reduced = stat("10% reduced Light Radius", "explicit.a", [-10]);
    expect(delta(mod("15% increased Light Radius", "explicit.a"), reduced)).toBeNull();
    expect(delta(mod("+5 to Dexterity", "explicit.b"), stat("+5 to Strength", "explicit.a", [5]))).toBeNull();
    expect(delta(mod("Cannot be Frozen", "explicit.a"), stat("Cannot be Frozen", "explicit.a", []))).toBeNull();
  });

  test("treats crafted, desecrated and fractured mods as the explicit stat, but not runes", () => {
    const mine = stat("+30% to Cold Resistance", "explicit.cold", [30]);
    for (const kind of ["crafted", "desecrated", "fractured"])
      expect(delta(mod("+34% to Cold Resistance", `${kind}.cold`), mine)).toBe(4);
    const rune = compareListing([mod("+18% to Cold Resistance", "rune.cold")], [mine]);
    expect(rune.rows[0]?.delta).toBeNull();
    expect(rune.missing).toEqual(["+30% to Cold Resistance"]);
  });

  test("marks mods searched directly, by an alternative stat or through a total", () => {
    const stats = [
      stat("+90 total maximum Life", "pseudo.life", [90], { enabled: true }),
      stat("+90 to maximum Life", "explicit.life", [90]),
      stat("+5 to Strength", "explicit.str", [5], { enabled: true, alt_stat_ids: ["explicit.str2"] }),
    ];
    const { rows, missing } = compareListing(
      [
        mod("+80 to maximum Life", "explicit.life", ["pseudo.life"]),
        mod("+7 to Strength", "explicit.str2"),
        mod("+5 to maximum Mana", "explicit.mana", ["pseudo.mana"]),
      ],
      stats,
    );
    expect(rows.map((r) => [r.searched, r.delta])).toEqual([
      [true, -10],
      [true, 2],
      [false, null],
    ]);
    expect(missing).toEqual([]);
  });
});
