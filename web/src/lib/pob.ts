import type { ItemClassKind, StatChange } from "@src/bindings";

/** The item classes PoB Redux can compare, as the settings group them (`pob.Comparable` in Go). */
export const CLASS_GROUPS = {
  weapons: ["weapon", "shield", "buckler", "focus", "quiver"],
  armour: ["helmet", "body_armour", "gloves", "boots"],
  jewellery: ["amulet", "ring", "belt", "jewel"],
  flasks: ["life_flask", "mana_flask", "charm"],
} as const satisfies Record<string, readonly ItemClassKind[]>;

export const COMPARABLE: readonly ItemClassKind[] = Object.values(CLASS_GROUPS).flat();

/** The stats the comparison shows, one line each group (`pob.stat.*`). */
export const STAT_GROUPS: readonly (readonly string[])[] = [
  ["CombinedDPS", "TotalDPS", "TotalDotDPS"],
  ["TotalEHP", "Life", "EnergyShield", "Mana", "Spirit"],
  ["Armour", "Evasion"],
  ["FireResist", "ColdResist", "LightningResist", "ChaosResist"],
  ["Str", "Dex", "Int", "EffectiveMovementSpeedMod"],
];

const PERCENT = /Resist$/;

/** The change as text, e.g. `+1,240` or `-20%`; null when it rounds to nothing. */
export function formatChange({ stat, from, to }: StatChange): string | null {
  const change = (to ?? 0) - (from ?? 0);
  // A multiplier: 1.3 is 30% faster.
  const speed = stat === "EffectiveMovementSpeedMod";
  const value = Math.round(speed ? change * 100 : change);
  if (value === 0) return null;
  const text = value.toLocaleString("en-US", { signDisplay: "always" });
  return speed || PERCENT.test(stat) ? `${text}%` : text;
}
