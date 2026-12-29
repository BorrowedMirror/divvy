import type { ListingMod_Serialize, StatFilter_Serialize } from "@src/bindings";

export type ListingModRow = {
  mod: ListingMod_Serialize;
  searched: boolean;
  /** The listing's roll minus the item's; null when the item lacks the stat or words it differently. */
  delta: number | null;
};

/** Mods that only differ in how they got on the item count as the same stat. */
const statKey = (id: string) => id.replace(/^(crafted|desecrated|fractured)\./, "explicit.");

const NUMBER = /-?\d[\d,]*(?:\.\d+)?/g;
const numbers = (text: string) => (text.match(NUMBER) ?? []).map((n) => Number(n.replaceAll(",", "")));
const wording = (text: string) => text.replace(/[+-]?\d[\d,]*(?:\.\d+)?/g, "#");

/** Which of the text's numbers the trade site compares; the others are part of its wording. */
function rolledIndexes({ text, item_values }: StatFilter_Serialize): number[] {
  const rolled: number[] = [];
  numbers(text).forEach((n, i) => {
    const next = item_values[rolled.length];
    if (typeof next === "number" && Math.abs(next) === Math.abs(n)) rolled.push(i);
  });
  return rolled;
}

function average(text: string, indexes: number[]): number {
  const rolled = numbers(text).filter((_, i) => indexes.includes(i));
  return rolled.reduce((sum, n) => sum + n, 0) / rolled.length;
}

/** The listed item's mods against the stats of the item being priced, and the stats it lacks. */
export function compareListing(
  mods: readonly ListingMod_Serialize[],
  stats: readonly StatFilter_Serialize[],
): { rows: ListingModRow[]; missing: string[] } {
  const keysOf = (s: StatFilter_Serialize) => [s.stat_id, ...s.alt_stat_ids].map(statKey);
  const searched = new Set(stats.filter((s) => s.enabled).flatMap(keysOf));
  const own = stats.filter((s) => !s.stat_id.startsWith("pseudo."));
  const listed = new Set(mods.map((m) => statKey(m.stat_id)));

  const rows = mods.map((mod) => {
    const key = statKey(mod.stat_id);
    const mine = own.find((s) => keysOf(s).includes(key) && wording(s.text) === wording(mod.text));
    const rolled = mine ? rolledIndexes(mine) : [];
    return {
      mod,
      searched: searched.has(key) || mod.totals.some((id) => searched.has(id)),
      delta:
        mine && rolled.length > 0
          ? Math.round((average(mod.text, rolled) - average(mine.text, rolled)) * 100) / 100
          : null,
    };
  });
  return { rows, missing: own.filter((s) => !keysOf(s).some((k) => listed.has(k))).map((s) => s.text) };
}
