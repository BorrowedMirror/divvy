import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test } from "vitest";

import type {
  Comparison_Serialize,
  PobSettings,
  PriceSummary_Serialize,
  SlotComparison_Serialize,
  SummarySection,
} from "@src/bindings";
import { useOverlayStore } from "@stores/overlay";
import { comparison, ipcError, itemCopied, parsedItem, priceSummary, settings } from "@test/fixtures";
import { callsOf, emitEvent, fail, flush, renderWithProviders, setupIpc } from "@test/ipc";
import { OverlayView } from "@views/overlay/OverlayView";

const ring = (...sections: SummarySection[]) =>
  itemCopied({
    item: parsedItem({ class: { type: "ring" } }),
    sections: sections.length > 0 ? sections : ["compare_build", "price_check"],
  });

async function mount(
  compare: () => unknown,
  pob: Partial<PobSettings> = {},
  item = ring(),
  handlers: Parameters<typeof setupIpc>[0] = {},
) {
  const calls = setupIpc({
    query_price: () => priceSummary(),
    get_settings: () => settings({ pob: { ...settings().pob, enabled: true, ...pob } }),
    compare_build: compare,
    ...handlers,
  });
  renderWithProviders(<OverlayView />);
  await flush();
  await emitEvent("item-copied", item);
  return calls;
}

function slot(overrides: Partial<SlotComparison_Serialize>): SlotComparison_Serialize {
  return {
    slot: "Ring 1",
    replaces: "Honour Knuckle",
    verdict: "upgrade",
    changes: [{ stat: "Life", from: 100, to: 150 }],
    requirements_short: [],
    others_short: [],
    not_counted: [],
    ...overrides,
  };
}

const rings = (...verdicts: SlotComparison_Serialize["verdict"][]): Comparison_Serialize => ({
  build: { name: "Nightfall", level: 65 },
  minions: false,
  slots: verdicts.map((verdict, i) => slot({ slot: `Ring ${i + 1}`, verdict })),
});

describe("BuildCompare", () => {
  test("the summary shows the verdict, the changes and the warnings", async () => {
    const calls = await mount(() => {
      const c = comparison();
      c.slots = c.slots.map((s) => ({ ...s, not_counted: ["Gain its Modifiers"] }));
      return c;
    });
    const row = await screen.findByTestId("slot-comparison");
    expect(screen.getByRole("heading", { name: "Build Nightfall (level 65)" })).toBeInTheDocument();
    expect(within(row).getByTestId("verdict")).toHaveTextContent("Sidegrade");
    expect(within(row).getByText("replaces Victory Star")).toHaveAttribute("title", "Victory Star, Tribal Mask");
    expect([...row.querySelectorAll("dl > div")].map((line) => line.textContent)).toEqual([
      "DPS-510",
      "EHP+539Life+85",
      "Cold+32%",
      "Dex-21",
    ]);
    expect(within(row).getByText("-510")).toHaveClass("text-bad");
    expect(within(row).getByText("+32%")).toHaveClass("text-good");
    expect(within(row).getByText("You don't meet: level 70")).toBeInTheDocument();
    expect(
      within(row).getByText("Anarchy Urge, Steelpoint Shoes needs 108 Dex; you would have 101."),
    ).toBeInTheDocument();
    expect(within(row).getByText("Not counted: Gain its Modifiers")).toBeInTheDocument();
    expect(callsOf(calls, "compare_build")).toHaveLength(1);
  });

  test("a warning about an item without a name names its slot", async () => {
    await mount(() => {
      const c = comparison();
      c.slots = c.slots.map((s) => ({ ...s, others_short: s.others_short.map((o) => ({ ...o, item: null })) }));
      return c;
    });
    expect(await screen.findByText("Boots needs 108 Dex; you would have 101.")).toBeInTheDocument();
  });

  test("the setting leaves the stats of the other slot out", async () => {
    await mount(() => rings("upgrade", "downgrade"), { both_slots: false });
    const [better, other] = await screen.findAllByTestId("slot-comparison");
    expect(better).toHaveTextContent("Life");
    expect(other).toHaveTextContent("Ring 2");
    expect(other).toHaveTextContent("Downgrade");
    expect(other).not.toHaveTextContent("Life");
    expect(screen.getAllByRole("button", { name: /^Equip in PoB/ })).toHaveLength(1);
  });

  test("both slots are shown in full, with one note on damage over time", async () => {
    await mount(() => rings("unclear", "unclear"));
    const rows = await screen.findAllByTestId("slot-comparison");
    expect(rows).toHaveLength(2);
    for (const row of rows) expect(row).toHaveTextContent("Life");
    expect(screen.getAllByText(/damage is over time/)).toHaveLength(1);
  });

  test("an equipped item offers nothing to equip", async () => {
    await mount(() => ({ ...rings(), slots: [slot({ verdict: "equipped", changes: [] })] }));
    expect(await screen.findByTestId("verdict")).toHaveTextContent("Equipped");
    expect(screen.queryByRole("button", { name: /^Equip in PoB/ })).not.toBeInTheDocument();
    expect(screen.queryByText("No change to your stats.")).not.toBeInTheDocument();
  });

  test("an empty slot and changes that round to nothing say so", async () => {
    const changes = [{ stat: "Life", from: 100, to: 100.2 }];
    await mount(() => ({ ...rings(), slots: [slot({ replaces: null, verdict: "similar", changes })] }));
    expect(await screen.findByText("empty slot")).toBeInTheDocument();
    expect(screen.getByText("No change to your stats.")).toBeInTheDocument();
  });

  test("equipping compares again", async () => {
    const user = userEvent.setup();
    let equipped = false;
    const calls = await mount(() => rings(equipped ? "equipped" : "upgrade"), {}, ring(), {
      equip_in_pob: () => {
        equipped = true;
        return null;
      },
    });
    await user.click(await screen.findByRole("button", { name: "Equip in PoB: Ring 1" }));
    await waitFor(() => expect(screen.getByTestId("verdict")).toHaveTextContent("Equipped"));
    expect(callsOf(calls, "equip_in_pob")[0]?.args).toEqual({ slot: "Ring 1" });
  });

  test("a failed equip keeps the comparison", async () => {
    const user = userEvent.setup();
    const calls = await mount(() => rings("upgrade"), {}, ring(), {
      equip_in_pob: () => fail(ipcError("pob", "no build is open")),
    });
    await user.click(await screen.findByRole("button", { name: "Equip in PoB: Ring 1" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Equip in PoB: Ring 1" })).toBeEnabled());
    expect(callsOf(calls, "compare_build")).toHaveLength(1);
  });

  test("a minion build says what is left out", async () => {
    await mount(() => ({ ...rings("unclear"), minions: true }));
    expect(await screen.findByText(/damage comes from minions/)).toBeInTheDocument();
    expect(screen.queryByText(/damage is over time/)).not.toBeInTheDocument();
  });

  test.each([
    ["above", ring("compare_build", "price_check")],
    ["below", ring("price_check", "compare_build")],
  ])("the summary shows it %s the price check", async (place, item) => {
    await mount(() => rings("upgrade"), {}, item);
    const box = await screen.findByTestId("build-compare");
    const after = box.compareDocumentPosition(screen.getByTestId("panel-body")) & Node.DOCUMENT_POSITION_FOLLOWING;
    expect(Boolean(after)).toBe(place === "above");
  });

  test("the compare hotkey shows only the comparison, without a price check", async () => {
    const calls = await mount(() => rings("upgrade"), {}, ring("compare_build"));
    expect(await screen.findByTestId("verdict")).toHaveTextContent("Upgrade");
    expect(callsOf(calls, "query_price")).toHaveLength(0);
    expect(screen.queryByTestId("panel-body")).not.toBeInTheDocument();
    await emitEvent("item-copied", ring("price_check"));
    expect(await screen.findByTestId("price-median")).toBeInTheDocument();
    expect(screen.queryByTestId("build-compare")).not.toBeInTheDocument();
  });

  test("a price that arrives after the compare hotkey is dropped", async () => {
    let answer: (s: PriceSummary_Serialize) => void = () => {};
    await mount(() => rings("upgrade"), {}, ring(), {
      query_price: () => new Promise((resolve) => (answer = resolve)),
    });
    await emitEvent("item-copied", ring("compare_build"));
    await act(async () => answer(priceSummary()));
    expect(useOverlayStore.getState().summary).toBeNull();
  });

  test("a closed PoB Redux is only reported when asked", async () => {
    const calls = await mount(() => fail(ipcError("pob_unavailable")));
    await waitFor(() => expect(callsOf(calls, "compare_build")).toHaveLength(1));
    await waitFor(() => expect(screen.queryByTestId("build-compare")).not.toBeInTheDocument());
    await emitEvent("item-copied", ring("compare_build"));
    expect(await screen.findByText(/PoB Redux isn't reachable/)).toBeInTheDocument();
  });

  test("a refused item shows PoB Redux's reason", async () => {
    await mount(() => fail(ipcError("pob", "could not parse the item")));
    expect(await screen.findByText("could not parse the item")).toBeInTheDocument();
  });

  test("a late answer for the previous item is dropped", async () => {
    const answers: ((c: Comparison_Serialize) => void)[] = [];
    await mount(() => new Promise((resolve) => answers.push(resolve)));
    await waitFor(() => expect(answers).toHaveLength(1));
    await emitEvent("item-copied", ring());
    await waitFor(() => expect(answers).toHaveLength(2));
    await act(async () => answers[1]?.(rings("downgrade")));
    await act(async () => answers[0]?.(rings("upgrade")));
    expect(screen.getByTestId("verdict")).toHaveTextContent("Downgrade");
  });

  test("a price check leaves it out", async () => {
    const calls = await mount(() => rings("upgrade"), {}, ring("price_check"));
    await screen.findByTestId("price-median");
    expect(callsOf(calls, "compare_build")).toHaveLength(0);
    expect(screen.queryByTestId("build-compare")).not.toBeInTheDocument();
  });
});
