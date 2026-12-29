import { screen } from "@testing-library/react";
import { expect, test } from "vitest";

import type { ListingMod_Serialize } from "@src/bindings";
import { filterSet, listingItem } from "@test/fixtures";
import { renderWithProviders, setupIpc } from "@test/ipc";
import { ListingCard } from "@views/overlay/ListingCard";

const mod = (text: string, more: Partial<ListingMod_Serialize> = {}): ListingMod_Serialize => ({
  text,
  stat_id: "implicit.a",
  totals: [],
  tiers: [],
  ranges: [],
  ...more,
});

test("a corrupted item without a name, an item level or full roll details", () => {
  setupIpc();
  const item = listingItem({
    name: null,
    base_type: "Crude Bow",
    rarity: "normal",
    corrupted: true,
    properties: [
      { name: "Two-Handed", value: "", augmented: false },
      { name: "Critical Hit Chance", value: "5.00%", augmented: false },
    ],
    mods: [
      mod("Cannot be Frozen"),
      mod("+9% to Chaos Resistance", { ranges: [{ min: 7, max: 13 }] }),
      mod("+1 to Level of all Skills", { tiers: ["S1"], ranges: [{ min: 1, max: 1 }] }),
    ],
  });
  renderWithProviders(<ListingCard item={item} itemLevel={null} stats={null} />);

  expect(screen.getAllByText("Crude Bow")).toHaveLength(1);
  expect(screen.getByText("Corrupted")).toBeInTheDocument();
  expect(screen.queryByText(/ilvl/)).not.toBeInTheDocument();
  expect(screen.getByText("Two-Handed").children).toHaveLength(0);
  expect(screen.getByText("5.00%")).toHaveClass("text-fg");
  const rolls = screen.getAllByRole("listitem").map((li) => li.children[1]?.textContent);
  expect(rolls).toEqual([undefined, "7 to 13", "S1 · 1"]);
});

test("a roll equal to or below the checked item's", () => {
  setupIpc();
  const item = listingItem({
    mods: [
      mod("+85 to maximum Life", { stat_id: "explicit.stat_3299347043" }),
      mod("+28% to Cold Resistance", { stat_id: "explicit.stat_4220027924" }),
    ],
  });
  renderWithProviders(<ListingCard item={item} itemLevel={82} stats={filterSet().stats} />);

  expect(screen.getByText("same")).toBeInTheDocument();
  expect(screen.getByText("-4")).toHaveClass("text-bad");
  expect(screen.queryByText(/Missing vs checked item/)).not.toBeInTheDocument();
});
