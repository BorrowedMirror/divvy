import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test } from "vitest";

import { useOverlayStore } from "@stores/overlay";
import { filterSet, itemCopied, listingItem, priceSummary, settings } from "@test/fixtures";
import { callsOf, renderWithProviders, setupIpc } from "@test/ipc";
import { Results } from "@views/overlay/Results";

const [first] = priceSummary().listings;
if (!first) throw new Error("fixture has listings");
const base = first;
const summary = priceSummary({
  listings: [
    {
      ...base,
      id: "1",
      seller: "Ann",
      whisper: "@Ann Hi",
      price: { amount: 40, currency: "chaos" },
      equivalent: { amount: 2, currency: "divine" },
    },
    { ...base, id: "2", seller: "Ann", whisper: "@Ann Hi again" },
    { ...base, id: "3", seller: "Bob", whisper: null, item_level: 79 },
  ],
});

test("groups by seller, shows equivalents and copies whispers", async () => {
  const user = userEvent.setup();
  const calls = setupIpc({ copy_text: () => null });
  renderWithProviders(<Results summary={summary} now={Date.parse("2026-11-06T00:00:00Z")} />);
  await waitFor(() => expect(screen.getAllByTestId("listing")).toHaveLength(2));
  const [ann, bob] = screen.getAllByTestId("listing") as [HTMLElement, HTMLElement];
  expect(within(ann).getByText("×2")).toBeInTheDocument();
  expect(within(ann).getByTestId("equivalent")).toHaveTextContent("≈ 2");
  expect(within(bob).queryByRole("button", { name: /Copy whisper/ })).not.toBeInTheDocument();
  await user.click(within(ann).getByRole("button", { name: "Copy whisper to Ann" }));
  expect(callsOf(calls, "copy_text")[0]?.args).toEqual({ text: "@Ann Hi" });
  expect(await screen.findByText("Whisper copied")).toBeInTheDocument();
});

test("ungrouped listings and chosen columns", async () => {
  setupIpc({
    get_settings: () =>
      settings({ overlay: { ...settings().overlay, group_by_seller: false, listing_columns: ["item_level"] } }),
  });
  renderWithProviders(<Results summary={summary} />);
  await waitFor(() => expect(screen.getAllByTestId("listing")).toHaveLength(3));
  expect(screen.getByRole("columnheader", { name: "Item level" })).toBeInTheDocument();
  expect(screen.queryByRole("columnheader", { name: "Seller" })).not.toBeInTheDocument();
  const rows = screen.getAllByTestId("listing");
  expect(within(rows[2] as HTMLElement).getByText("79")).toBeInTheDocument();
});

test("item level and stock columns show a dash when the listing has none", async () => {
  setupIpc({
    get_settings: () =>
      settings({
        overlay: { ...settings().overlay, group_by_seller: false, listing_columns: ["item_level", "stock"] },
      }),
  });
  const stocked = priceSummary({
    listings: [
      { ...base, id: "1", item_level: null, stack_size: null },
      { ...base, id: "2", item_level: 80, stack_size: 12 },
    ],
  });
  renderWithProviders(<Results summary={stocked} />);
  await waitFor(() => expect(screen.getAllByTestId("listing")).toHaveLength(2));
  const [bare, full] = screen.getAllByTestId("listing") as [HTMLElement, HTMLElement];
  expect(within(bare).getAllByText("—")).toHaveLength(2);
  expect(within(full).getByText("80")).toBeInTheDocument();
  expect(within(full).getByText("12")).toBeInTheDocument();
});

describe("listing item card", () => {
  const listings = [
    { ...base, id: "1", seller: "Ann" },
    { ...base, id: "2", seller: "Bob", item: null },
    {
      ...base,
      id: "3",
      seller: "Cid",
      item: listingItem({ name: null, base_type: "Ruby", mods: [], unidentified: true }),
    },
  ];
  const row = (name: string) => {
    const r = screen.getByText(name).closest("tr");
    if (!r) throw new Error(`no row for ${name}`);
    return r;
  };

  test("compares the item pointed at with the one being priced", async () => {
    const user = userEvent.setup();
    setupIpc();
    useOverlayStore.getState().itemCopied(itemCopied({ filters: filterSet() }));
    renderWithProviders(<Results summary={priceSummary({ listings })} />);
    await user.hover(row("Ann"));
    const card = await screen.findByTestId("listing-card");
    expect(within(card).getByText("Foe Crown")).toBeInTheDocument();
    expect(within(card).getByText("P6 + P4 · 80 to 104")).toBeInTheDocument();
    expect(within(card).getByText("+12")).toBeInTheDocument();
    expect(within(card).getByText("+97 to maximum Life").closest("li")).toHaveAttribute("data-searched", "true");
    expect(within(card).getByText("Missing vs checked item: +32% to Cold Resistance")).toBeInTheDocument();
    await user.unhover(row("Ann"));
    await waitFor(() => expect(screen.queryByTestId("listing-card")).not.toBeInTheDocument());
  });

  test("shows only the item when comparing is off", async () => {
    const user = userEvent.setup();
    setupIpc({
      get_settings: () => settings({ summary: { ...settings().summary, compare_listings: false } }),
    });
    useOverlayStore.getState().itemCopied(itemCopied({ filters: filterSet() }));
    renderWithProviders(<Results summary={priceSummary({ listings })} />);
    await user.hover(row("Ann"));
    const card = await screen.findByTestId("listing-card");
    expect(within(card).getByText("+97 to maximum Life").closest("li")).toHaveAttribute("data-searched", "false");
    expect(within(card).queryByText("+12")).not.toBeInTheDocument();
    expect(within(card).queryByText(/Missing vs checked item/)).not.toBeInTheDocument();
  });

  test("opens from the keyboard, and only for listings with an item", async () => {
    setupIpc();
    renderWithProviders(<Results summary={priceSummary({ listings })} />);
    expect(row("Bob")).not.toHaveAttribute("tabindex");
    act(() => row("Cid").focus());
    const card = await screen.findByTestId("listing-card");
    expect(within(card).getByText("Ruby")).toBeInTheDocument();
    expect(within(card).getByText("Unidentified")).toBeInTheDocument();
  });
});
