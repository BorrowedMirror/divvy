import type { Rarity } from "@src/bindings";

export const PILL = "inline-flex items-center gap-1 rounded-full px-1.5 py-0.5";

export const RARITY_CLASS: Record<Rarity, string> = {
  normal: "text-rarity-normal",
  magic: "text-rarity-magic",
  rare: "text-rarity-rare",
  unique: "text-rarity-unique",
  currency: "text-rarity-currency",
  gem: "text-rarity-gem",
  other: "text-fg",
};
