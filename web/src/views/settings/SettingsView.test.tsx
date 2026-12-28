import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, test } from "vitest";

import type { Settings_Serialize } from "@src/bindings";
import { useSettingsStore } from "@stores/settings";
import { diagnostics, ipcError, pobBuilds, settings } from "@test/fixtures";
import { callsOf, emitEvent, fail, flush, renderWithProviders, setupIpc } from "@test/ipc";
import { SettingsView } from "@views/settings/SettingsView";

async function mount(handlers: Parameters<typeof setupIpc>[0] = {}) {
  const calls = setupIpc(handlers);
  const utils = renderWithProviders(<SettingsView onOpenDiagnostics={() => {}} />);
  await screen.findByRole("tab", { name: "General" });
  return { calls, ...utils };
}

const draft = () => useSettingsStore.getState().draft as Settings_Serialize;

describe("SettingsView", () => {
  test("shows loading then the general tab", async () => {
    await mount();
    expect(screen.getByRole("heading", { name: "Settings" })).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Language" })).toHaveTextContent("English");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  test("the sidebar shows the diagnostics summary and the version", async () => {
    await mount();
    const button = screen.getByRole("button", { name: "Diagnostics" });
    await waitFor(() => expect(button).toHaveAccessibleDescription("3 unavailable"));
    expect(screen.getByText("v0.1.0-rc.1")).toBeInTheDocument();
  });

  test("renders before diagnostics load, with no league or opacity set", async () => {
    const user = userEvent.setup();
    await mount({
      get_diagnostics: () => new Promise(() => {}),
      get_settings: () =>
        settings({
          league: { auto_detect: false, league: null },
          overlay: { ...settings().overlay, opacity: null },
        }),
    });
    expect(screen.getByRole("button", { name: "Diagnostics" })).not.toHaveAccessibleDescription();
    await user.click(screen.getByRole("tab", { name: "Price check" }));
    expect(screen.getByRole("combobox", { name: "League" })).not.toHaveTextContent("Standard");
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    expect(screen.getByRole("slider", { name: "Opacity" })).toHaveAttribute("aria-valuetext", "100%");
  });

  test("the sidebar says all working when every capability is there", async () => {
    const all = diagnostics();
    await mount({
      get_diagnostics: () =>
        diagnostics({
          capabilities: {
            ...all.capabilities,
            overlay_click_through: true,
            passive_hook: true,
            keystroke_injection: true,
          },
        }),
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Diagnostics" })).toHaveAccessibleDescription("All working"),
    );
  });

  test("search narrows the sidebar to sections with matching settings", async () => {
    const user = userEvent.setup();
    await mount();
    const search = screen.getByRole("searchbox", { name: "Search settings" });
    await user.type(search, "backdrop");
    expect(screen.getAllByRole("tab")).toHaveLength(1);
    expect(screen.getByRole("tab", { name: /Overlay/ })).toHaveTextContent("Backdrop behind the panel");
    await user.clear(search);
    await user.type(search, "zzz");
    expect(screen.queryAllByRole("tab")).toHaveLength(0);
    expect(screen.getByText("No matching settings")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    expect(screen.getAllByRole("tab")).toHaveLength(9);
  });

  test("Ctrl+K focuses the search", async () => {
    const user = userEvent.setup();
    await mount();
    await user.keyboard("{Control>}k{/Control}");
    expect(screen.getByRole("searchbox", { name: "Search settings" })).toHaveFocus();
  });

  test("load failure shows an error", async () => {
    setupIpc({ get_settings: () => fail("nope") });
    renderWithProviders(<SettingsView />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't load settings.");
  });

  test("general tab edits enable save; save calls save_settings and toasts", async () => {
    const user = userEvent.setup();
    const { calls } = await mount();
    await user.click(within(screen.getByRole("group", { name: "Theme" })).getByRole("button", { name: "Light" }));
    await user.click(screen.getByRole("combobox", { name: "Colour palette" }));
    await user.click(await screen.findByRole("option", { name: "Graphite" }));
    await user.click(screen.getByRole("switch", { name: "Start minimised to tray" }));
    expect(draft().ui).toEqual({
      language: "en",
      theme: "light",
      palette: "graphite",
      start_minimised: true,
      check_updates: true,
      onboarding_done: false,
      autostart: false,
    });

    expect(screen.getByRole("status")).toHaveTextContent("3 unsaved changes");

    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(callsOf(calls, "save_settings")).toHaveLength(1));
    expect((callsOf(calls, "save_settings")[0]?.args?.settings as Settings_Serialize | undefined)?.ui.theme).toBe(
      "light",
    );
    expect(await screen.findByText("Settings saved")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.queryByText(/unsaved change/)).not.toBeInTheDocument();
  });

  test("language select changes ui.language", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("combobox", { name: "Language" }));
    await user.click(await screen.findByRole("option", { name: "Deutsch" }));
    expect(draft().ui.language).toBe("de");
  });

  test("ready notice switch toggles overlay.ready_notice", async () => {
    const user = userEvent.setup();
    await mount();
    const before = draft().overlay.ready_notice;
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    await user.click(screen.getByRole("switch", { name: "Show a notice over the game when Divvy finds it" }));
    expect(draft().overlay.ready_notice).toBe(!before);
  });

  test("check for updates switch toggles ui.check_updates", async () => {
    const user = userEvent.setup();
    await mount();
    const toggle = screen.getByRole("switch", { name: /Check for updates automatically/ });
    expect(toggle).toBeChecked();
    await user.click(toggle);
    expect(draft().ui.check_updates).toBe(false);
  });

  test("discard reverts edits", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("switch", { name: "Start minimised to tray" }));
    await user.click(screen.getByRole("button", { name: "Discard changes" }));
    expect(draft().ui.start_minimised).toBe(false);
  });

  test("save errors are displayed", async () => {
    const user = userEvent.setup();
    await mount({ save_settings: () => fail(ipcError("config", "disk full")) });
    await user.click(screen.getByRole("switch", { name: "Start minimised to tray" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Couldn't save: disk full")).toBeInTheDocument();
  });

  test("price check tab: source, league, toggles, widen, contact validation", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Price check" }));

    await user.click(screen.getByRole("combobox", { name: "Price source" }));
    await user.click(await screen.findByRole("option", { name: "poe2scout" }));
    expect(draft().trade.source).toBe("poe2_scout");

    const league = screen.getByRole("combobox", { name: "League" });
    expect(league).toHaveAttribute("data-disabled");
    await user.click(screen.getByRole("switch", { name: "Detect league automatically" }));
    await user.click(screen.getByRole("combobox", { name: "League" }));
    await user.click(await screen.findByRole("option", { name: "Dawn of the Hunt" }));
    expect(draft().league).toEqual({ auto_detect: false, league: "Dawn of the Hunt" });

    const sellers = screen.getByRole("group", { name: "Default sellers" });
    expect(within(sellers).getByRole("button", { name: "Any" })).toHaveAttribute("aria-pressed", "true");
    await user.click(within(sellers).getByRole("button", { name: "Online" }));
    await user.click(screen.getByRole("switch", { name: "Enable all stats by default" }));
    expect(draft().trade).toMatchObject({ sellers: "online", enable_all_stats: true });

    const widen = screen.getByRole("textbox", { name: "Widen stat ranges (%)" });
    fireEvent.change(widen, { target: { value: "150" } });
    fireEvent.blur(widen);
    expect(await screen.findByText("Enter a value between 0 and 100.")).toBeInTheDocument();

    const contact = screen.getByLabelText("Contact e-mail");
    await user.type(contact, "nope");
    expect(screen.getByText("Enter a valid e-mail address or leave it empty.")).toBeInTheDocument();
    expect(screen.getByText("Fix the highlighted fields before saving.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();

    await user.clear(contact);
    expect(draft().trade.contact).toBeNull();
  });

  test("price check tab shows league load failures", async () => {
    const user = userEvent.setup();
    await mount({ list_leagues: () => fail(ipcError("trade", "offline")) });
    await user.click(screen.getByRole("tab", { name: "Price check" }));
    expect(await screen.findByText("Couldn't load leagues: offline")).toBeInTheDocument();
  });

  test("overlay tab edits auto-hide, opacity and side", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    const autoHide = screen.getByRole("textbox", { name: "Auto-hide delay (ms)" });
    fireEvent.change(autoHide, { target: { value: "3000" } });
    fireEvent.blur(autoHide);
    const opacity = screen.getByRole("slider", { name: "Opacity" });
    expect(opacity).toHaveAttribute("aria-valuetext", "100%");
    act(() => opacity.focus());
    await user.keyboard("{ArrowLeft}{ArrowLeft}");
    expect(opacity).toHaveAttribute("aria-valuetext", "90%");
    fireEvent.change(autoHide, { target: { value: "10001" } });
    fireEvent.blur(autoHide);
    expect(await screen.findByText(/between 0 and 10000/)).toBeInTheDocument();
    await user.click(screen.getByRole("combobox", { name: "Position" }));
    await user.click(await screen.findByRole("option", { name: "Right edge" }));
    expect(draft().overlay).toMatchObject({ auto_hide_ms: 10001, opacity: 0.9, side: "right" });
  });

  test("overlay tab sets the panel width and maximum height", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    const width = screen.getByRole("textbox", { name: "Panel width (px)" });
    const maxHeight = screen.getByRole("textbox", { name: "Maximum panel height (px)" });
    expect(width).toHaveValue("420");
    expect(maxHeight).toHaveValue("");
    expect(maxHeight).toHaveAttribute("placeholder", "Fit to screen");

    fireEvent.change(width, { target: { value: "600" } });
    fireEvent.blur(width);
    fireEvent.change(maxHeight, { target: { value: "700" } });
    fireEvent.blur(maxHeight);
    expect(draft().overlay).toMatchObject({ width: 600, max_height: 700 });

    fireEvent.change(width, { target: { value: "2000" } });
    fireEvent.blur(width);
    expect(draft().overlay.width).toBe(960);

    fireEvent.change(maxHeight, { target: { value: "" } });
    fireEvent.blur(maxHeight);
    expect(draft().overlay.max_height).toBe(0);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  test("an out-of-range panel size from elsewhere is flagged", async () => {
    await mount({ get_settings: () => settings({ overlay: { ...settings().overlay, width: 100, max_height: 50 } }) });
    await userEvent.setup().click(screen.getByRole("tab", { name: "Overlay" }));
    expect(screen.getByText("Enter a whole number between 360 and 960.")).toBeInTheDocument();
    expect(screen.getByText(/between 200 and 4000/)).toBeInTheDocument();
  });

  test("price check tab sets seller grouping, listing columns and the listing count", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Price check" }));
    await user.click(screen.getByRole("switch", { name: "Group listings by seller" }));
    await user.click(screen.getByRole("button", { name: "Item level" }));
    await user.click(screen.getByRole("button", { name: "Seller" }));
    expect(draft().overlay).toMatchObject({ group_by_seller: false, listing_columns: ["item_level", "listed"] });
    await user.click(screen.getByRole("combobox", { name: "Listings to fetch" }));
    await user.click(await screen.findByRole("option", { name: "40" }));
    await user.click(screen.getByRole("switch", { name: /Compare prices across currencies/ }));
    expect(draft().trade).toMatchObject({ listing_count: 40, convert_prices: false });
    await user.click(screen.getByRole("switch", { name: /Remember stat choices per item type/ }));
    expect(draft().trade.remember_filters).toBe(false);
  });

  test("batch 3 settings: panel size, backdrop, close on game focus, start on login", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    await user.click(within(screen.getByRole("group", { name: "Panel size" })).getByRole("button", { name: "125%" }));
    await user.click(
      within(screen.getByRole("group", { name: "Backdrop behind the panel" })).getByRole("button", { name: "Strong" }),
    );
    await user.click(screen.getByRole("switch", { name: "Close a pinned panel when I click back into the game" }));
    expect(draft().overlay).toMatchObject({ scale: 1.25, backdrop_dim: 0.8, close_pinned_on_game_focus: true });
    await user.click(screen.getByRole("tab", { name: "General" }));
    await user.click(screen.getByRole("switch", { name: "Start Divvy when I log in" }));
    expect(draft().ui.autostart).toBe(true);
  });

  test("a ?tab= hash opens that tab, also while already open", async () => {
    await mount({ waystone_mods: () => [] });
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
    await act(async () => {
      window.location.hash = "#/settings?tab=waystones";
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    });
    expect(screen.getByRole("tab", { name: "Waystones" })).toHaveAttribute("aria-selected", "true");
    window.location.hash = "";
  });

  test("waystones tab flags mods from the catalogue, searches and applies presets", async () => {
    const user = userEvent.setup();
    await mount({
      waystone_mods: () => [
        { text: "Players have -#% to all maximum Resistances", group: "player" },
        { text: "Monsters fire # additional Projectiles", group: "monster" },
        { text: "#% increased Pack Size in Map", group: "area" },
      ],
    });
    await user.click(screen.getByRole("tab", { name: "Waystones" }));
    expect(await screen.findAllByTestId("waystone-catalog-row")).toHaveLength(3);
    const projectiles = screen.getByRole("radiogroup", { name: "Flag for Monsters fire # additional Projectiles" });
    expect(within(projectiles).getByRole("radio", { name: "Ignore" })).toHaveAttribute("aria-checked", "true");
    const res = screen.getByRole("radiogroup", { name: "Flag for Players have -#% to all maximum Resistances" });
    expect(within(res).getByRole("radio", { name: "Danger" })).toHaveAttribute("aria-checked", "true");
    await user.click(within(projectiles).getByRole("radio", { name: "Warn" }));
    expect(draft().waystone.flags["Monsters fire # additional Projectiles"]).toBe("warn");
    await user.click(
      within(screen.getByRole("radiogroup", { name: "Flag for #% increased Pack Size in Map" })).getByRole("radio", {
        name: "Ignore",
      }),
    );
    expect(draft().waystone.flags["#% increased Pack Size in Map"]).toBeUndefined();
    await user.type(screen.getByRole("searchbox", { name: "Search waystone mods" }), "pack");
    await waitFor(() => expect(screen.getAllByTestId("waystone-catalog-row")).toHaveLength(1));
    await user.click(screen.getByRole("combobox", { name: "Preset" }));
    await user.click(await screen.findByRole("option", { name: "Clear all flags" }));
    expect(draft().waystone.flags).toEqual({});
  });

  test("the dangers preset adds the usual dangers and keeps the player's own flags", async () => {
    const user = userEvent.setup();
    await mount({
      waystone_mods: () => [],
      get_settings: () =>
        settings({
          waystone: { flags: { "Area is haunted": "good", "Monsters fire # additional Projectiles": "good" } },
        }),
    });
    await user.click(screen.getByRole("tab", { name: "Waystones" }));
    await user.click(screen.getByRole("combobox", { name: "Preset" }));
    await user.click(await screen.findByRole("option", { name: "Common dangers" }));
    expect(draft().waystone.flags).toEqual({
      "Area is haunted": "good",
      "Players have -#% to all maximum Resistances": "danger",
      "Players have #% less Recovery Rate of Life and Energy Shield": "danger",
      "Monsters fire # additional Projectiles": "danger",
    });
  });

  test("results placement shows the overflow choice only when stacked", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Price check" }));
    const placement = screen.getByRole("group", { name: "Position in the panel" });
    await user.click(within(placement).getByRole("button", { name: "Above" }));
    await user.click(screen.getByRole("combobox", { name: "Items with many stats" }));
    await user.click(await screen.findByRole("option", { name: "Move them to the left" }));
    expect(draft().overlay).toMatchObject({ results: "above", results_overflow: "left" });
    await user.click(within(placement).getByRole("button", { name: "Right" }));
    expect(screen.queryByRole("combobox", { name: "Items with many stats" })).not.toBeInTheDocument();
    expect(draft().overlay.results).toBe("right");
  });

  test("item link chips", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    expect(screen.getByRole("button", { name: "Wiki" })).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByRole("button", { name: "Wiki" }));
    expect(draft().overlay.links).toEqual({ poe2db: true, wiki: false, craft_of_exile: true });
  });

  test("in game tab edits chat commands, stash searches and ctrl+scroll", async () => {
    const user = userEvent.setup();
    const { calls } = await mount();
    await user.click(screen.getByRole("tab", { name: "In game" }));
    expect(screen.getAllByTestId("chat-command")).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Add command" }));
    const text = screen.getByRole("textbox", { name: "Command 2" });
    await user.clear(text);
    await user.type(text, "/kingsmarch");
    await user.click(
      within(screen.getAllByTestId("chat-command")[1] as HTMLElement).getByRole("checkbox", { name: "Send" }),
    );
    const hotkey = screen.getByRole("button", { name: /^Command 2 hotkey/ });
    await user.click(hotkey);
    fireEvent.keyDown(hotkey, { code: "F6" });
    expect(draft().chat.commands[1]).toEqual({ chord: { modifiers: [], key: "F6" }, text: "/kingsmarch", send: false });
    expect(callsOf(calls, "rebind_hotkey")).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Add search" }));
    await user.type(screen.getByRole("textbox", { name: "Search 1" }), "rarity: rare");
    expect(draft().stash.searches[0]?.text).toBe("rarity: rare");
    await user.click(screen.getByRole("switch", { name: /Switch stash tabs with Ctrl/ }));
    expect(draft().stash.ctrl_scroll_tabs).toBe(true);
    await user.click(screen.getByRole("button", { name: "Remove /kingsmarch" }));
    expect(draft().chat.commands).toHaveLength(1);
  });

  test("editing, binding and removing a stash search leaves the others alone", async () => {
    const user = userEvent.setup();
    const search = (text: string) => ({ chord: { modifiers: [], key: "" }, text });
    await mount({
      get_settings: () =>
        settings({ stash: { ...settings().stash, searches: [search("rarity: rare"), search("ilvl: 82")] } }),
    });
    await user.click(screen.getByRole("tab", { name: "In game" }));
    await user.type(screen.getByRole("textbox", { name: "Search 2" }), "!");
    const hotkey = screen.getByRole("button", { name: /^Search 2 hotkey/ });
    await user.click(hotkey);
    fireEvent.keyDown(hotkey, { code: "F6" });
    expect(draft().stash.searches).toEqual([
      search("rarity: rare"),
      { chord: { modifiers: [], key: "F6" }, text: "ilvl: 82!" },
    ]);
    await user.click(screen.getByRole("button", { name: "Remove rarity: rare" }));
    expect(draft().stash.searches.map((s) => s.text)).toEqual(["ilvl: 82!"]);
  });

  test("in game tab explains placeholders and finds the game log", async () => {
    const user = userEvent.setup();
    const found = "/games/Path of Exile 2/logs/Client.txt";
    const { calls } = await mount({ find_game_log: (a) => (a?.configured === "" ? found : null) });
    await user.click(screen.getByRole("tab", { name: "In game" }));
    expect(screen.getByText("Your current area.")).toBeInTheDocument();
    expect(await screen.findByText(`Reading ${found}`)).toBeInTheDocument();
    await user.type(screen.getByRole("textbox", { name: "Game log file (Client.txt)" }), "/nope");
    expect(await screen.findByText(/No game log found/)).toBeInTheDocument();
    expect(draft().chat).toEqual({ commands: draft().chat.commands, game_log: "/nope" });
    expect(draft().chat.commands).toHaveLength(1);
    expect(callsOf(calls, "find_game_log").at(-1)?.args).toEqual({ configured: "/nope" });
  });

  test("in game hotkeys reject a chord another hotkey uses", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "In game" }));
    await user.click(screen.getByRole("button", { name: "Add search" }));
    const hotkey = screen.getByRole("button", { name: /^Search 1 hotkey/ });
    await user.click(hotkey);
    fireEvent.keyDown(hotkey, { code: "F5" });
    expect(await screen.findByText("This shortcut is already used by another action.")).toBeInTheDocument();
    expect(draft().stash.searches[0]?.chord.key).toBe("");
  });

  test("forget remembered stat choices", async () => {
    const user = userEvent.setup();
    const { calls } = await mount({ clear_filter_memory: () => null });
    await user.click(screen.getByRole("tab", { name: "Price check" }));
    await user.click(screen.getByRole("button", { name: "Forget remembered choices" }));
    expect(callsOf(calls, "clear_filter_memory")).toHaveLength(1);
    expect(await screen.findByText("Forgotten.")).toBeInTheDocument();
  });

  test("clearing a numeric field keeps the last valid value instead of null", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    const autoHide = screen.getByRole("textbox", { name: "Auto-hide delay (ms)" });
    fireEvent.change(autoHide, { target: { value: "" } });
    fireEvent.blur(autoHide);
    await user.click(screen.getByRole("tab", { name: "Price check" }));
    const widen = screen.getByRole("textbox", { name: "Widen stat ranges (%)" });
    fireEvent.change(widen, { target: { value: "" } });
    fireEvent.blur(widen);
    expect(draft().overlay.auto_hide_ms).toBe(1500);
    expect(draft().trade.widen_pct).toBe(10);
  });

  test("labels point at their controls", async () => {
    await mount();
    expect(screen.getByText("Language", { selector: "label" })).toHaveAttribute("for", "set-language");
    expect(document.getElementById("set-language")).not.toBeNull();
  });

  test("platform tab sets and clears the backend override", async () => {
    const user = userEvent.setup();
    await mount();
    await user.click(screen.getByRole("tab", { name: "Platform" }));
    await user.click(screen.getByRole("combobox", { name: "Platform backend" }));
    await user.click(await screen.findByRole("option", { name: "X11 / XWayland" }));
    expect(draft().platform.backend_override).toBe("x11");
    await user.click(screen.getByRole("combobox", { name: "Platform backend" }));
    await user.click(await screen.findByRole("option", { name: "Automatic" }));
    expect(draft().platform.backend_override).toBeNull();
  });

  test("settings-changed adopts external settings when clean", async () => {
    await mount();
    await flush();
    await emitEvent("settings-changed", {
      settings: settings({
        ui: {
          language: "en",
          theme: "light",
          palette: "ember",
          start_minimised: true,
          check_updates: true,
          onboarding_done: false,
          autostart: false,
        },
      }),
    });
    expect(screen.getByRole("switch", { name: "Start minimised to tray" })).toBeChecked();
  });

  test("settings-changed with unsaved edits offers to load the latest", async () => {
    const user = userEvent.setup();
    await mount();
    await flush();
    await user.click(screen.getByRole("tab", { name: "Overlay" }));
    const autoHide = screen.getByRole("textbox", { name: "Auto-hide delay (ms)" });
    fireEvent.change(autoHide, { target: { value: "3000" } });
    fireEvent.blur(autoHide);
    await emitEvent("settings-changed", {
      settings: settings({
        overlay: {
          auto_hide_ms: 2000,
          opacity: 1,
          side: "cursor",
          group_by_seller: true,
          listing_columns: ["seller", "listed"],
          scale: 1,
          width: 420,
          max_height: 0,
          backdrop_dim: 0.6,
          close_pinned_on_game_focus: false,
          ready_notice: true,
          links: { poe2db: true, wiki: true, craft_of_exile: true },
          results: "below",
          results_overflow: "none",
        },
      }),
    });
    expect(screen.getByText("Settings were changed elsewhere.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Load latest" }));
    expect(draft().overlay.auto_hide_ms).toBe(2000);
  });

  test("non-conflicting external changes merge into unsaved edits", async () => {
    const user = userEvent.setup();
    await mount();
    await flush();
    await user.click(screen.getByRole("switch", { name: "Start minimised to tray" }));
    await emitEvent("settings-changed", {
      settings: settings({
        ui: {
          language: "en",
          theme: "light",
          palette: "ember",
          start_minimised: false,
          check_updates: true,
          onboarding_done: false,
          autostart: false,
        },
      }),
    });
    expect(screen.queryByText("Settings were changed elsewhere.")).toBeNull();
    expect(draft().ui).toMatchObject({
      theme: "light",
      palette: "ember",
      start_minimised: true,
      check_updates: true,
      onboarding_done: false,
      autostart: false,
    });
  });
});

describe("hotkeys tab", () => {
  async function openHotkeys(handlers: Parameters<typeof setupIpc>[0] = {}) {
    const user = userEvent.setup();
    const res = await mount(handlers);
    await user.click(screen.getByRole("tab", { name: "Hotkeys" }));
    return { user, ...res };
  }

  test("clears a hotkey so it shows Not set and frees its chord", async () => {
    const { user, calls } = await openHotkeys();
    await user.click(screen.getByRole("button", { name: "Clear the Price check shortcut" }));
    await waitFor(() => expect(callsOf(calls, "rebind_hotkey")).toHaveLength(1));
    expect(callsOf(calls, "rebind_hotkey")[0]?.args).toEqual({
      action: "price_check",
      chord: { modifiers: [], key: "" },
    });
    expect(await screen.findByRole("button", { name: /^Price check Not set$/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Clear the Price check shortcut" })).toBeDisabled();
    expect(draft().hotkeys.price_check).toEqual({ modifiers: [], key: "" });
  });

  test("records a chord from keydown and rebinds it", async () => {
    const { user, calls } = await openHotkeys();
    const btn = screen.getByRole("button", { name: /^Price check Ctrl\+P$/ });
    await user.click(btn);
    expect(btn).toHaveTextContent("Press keys…");
    fireEvent.keyDown(btn, { code: "ControlLeft", ctrlKey: true });
    expect(btn).toHaveTextContent("Press keys…");
    fireEvent.keyDown(btn, { code: "KeyE", ctrlKey: true, shiftKey: true });
    await waitFor(() => expect(callsOf(calls, "rebind_hotkey")).toHaveLength(1));
    expect(callsOf(calls, "rebind_hotkey")[0]?.args).toEqual({
      action: "price_check",
      chord: { modifiers: ["ctrl", "shift"], key: "KeyE" },
    });
    expect(await screen.findByRole("button", { name: /^Price check Ctrl\+Shift\+E$/ })).toBeInTheDocument();
    expect(draft().hotkeys.price_check).toEqual({ modifiers: ["ctrl", "shift"], key: "KeyE" });
  });

  const pill = (name: string) => screen.getByRole("button", { name });

  test("pinned hotkeys follow the shared key", async () => {
    const { user, calls } = await openHotkeys();
    expect(pill("Item summary (pinned) Ctrl+Alt+D")).toBeInTheDocument();
    const hold = within(screen.getByRole("group", { name: "Hold to open pinned" }));
    await user.click(hold.getByRole("button", { name: "Shift" }));
    expect(draft().hotkeys.pinned_modifier).toBe("shift");
    expect(pill("Item summary (pinned) Ctrl+Shift+D")).toBeInTheDocument();
    await user.click(hold.getByRole("button", { name: "Off" }));
    expect(pill("Item summary (pinned) Not set")).toHaveTextContent("Add pinned key");
    expect(callsOf(calls, "rebind_hotkey")).toHaveLength(0);
  });

  test("a pinned hotkey takes a key of its own, none, or follows again", async () => {
    const { user, calls } = await openHotkeys();
    const record = async (name: string, init: KeyboardEventInit) => {
      await user.click(pill(name));
      fireEvent.keyDown(pill(name), init);
    };
    await record("Item summary (pinned) Ctrl+Alt+D", { code: "F8" });
    expect(await screen.findByRole("button", { name: "Item summary (pinned) F8" })).toBeInTheDocument();
    expect(callsOf(calls, "rebind_hotkey")[0]?.args).toMatchObject({ action: "item_summary_pinned" });
    expect(draft().hotkeys.item_summary_pinned).toEqual({ modifiers: [], key: "F8" });
    expect(draft().hotkeys.item_summary.key).toBe("KeyD");

    await user.click(pill("Clear the Item summary (pinned) shortcut"));
    expect(await screen.findByRole("button", { name: "Item summary (pinned) Not set" })).toBeInTheDocument();
    expect(draft().hotkeys.item_summary_pinned).toEqual({ modifiers: [], key: "" });

    await record("Item summary (pinned) Not set", { code: "KeyD", ctrlKey: true, altKey: true });
    expect(await screen.findByRole("button", { name: "Item summary (pinned) Ctrl+Alt+D" })).toBeInTheDocument();
    expect(draft().hotkeys.item_summary_pinned).toBeNull();
  });

  test("a hotkey may take the chord of its own following variant, but not another's", async () => {
    const { user, calls } = await openHotkeys();
    const btn = screen.getByRole("button", { name: /^Item summary Ctrl\+D$/ });
    await user.click(btn);
    fireEvent.keyDown(btn, { code: "KeyP", ctrlKey: true, altKey: true });
    expect(await screen.findByText("This shortcut is already used by another action.")).toBeInTheDocument();
    await user.click(btn);
    fireEvent.keyDown(btn, { code: "KeyD", ctrlKey: true, altKey: true });
    await waitFor(() => expect(callsOf(calls, "rebind_hotkey")).toHaveLength(1));
    expect(await screen.findByRole("button", { name: "Item summary (pinned) Not set" })).toBeInTheDocument();
  });

  test("a clash on a pinned hotkey is shown in its row", async () => {
    const { user } = await openHotkeys();
    await user.click(pill("Price check (pinned) Ctrl+Alt+P"));
    fireEvent.keyDown(pill("Price check (pinned) Ctrl+Alt+P"), { code: "KeyD", ctrlKey: true });
    expect(await screen.findByRole("alert")).toHaveTextContent("already used by another action");
  });

  test("rebind persists without a false external-change banner, even with unsaved edits", async () => {
    const { user } = await openHotkeys();
    await flush();
    await user.click(screen.getByRole("switch", { name: /Advanced item copy/ }));
    const btn = screen.getByRole("button", { name: /^Open settings F10$/ });
    await user.click(btn);
    fireEvent.keyDown(btn, { code: "F9" });
    expect(await screen.findByRole("button", { name: /^Open settings F9$/ })).toBeInTheDocument();
    const st = useSettingsStore.getState();
    expect(st.base?.hotkeys.open_settings).toEqual({ modifiers: [], key: "F9" });
    expect(st.draft?.hotkeys.advanced_copy).toBe(true);
    expect(st.externalChange).toBe(false);
    expect(screen.queryByText("Settings were changed elsewhere.")).toBeNull();
  });

  test("needs a modifier for plain keys; Esc cancels", async () => {
    const { user, calls } = await openHotkeys();
    const btn = screen.getByRole("button", { name: /^Price check Ctrl\+P$/ });
    await user.click(btn);
    fireEvent.keyDown(btn, { code: "KeyQ" });
    expect(screen.getByRole("alert")).toHaveTextContent(/Add Ctrl, Alt, Shift or Meta/);
    fireEvent.keyDown(btn, { code: "Escape" });
    expect(btn).toHaveTextContent("Ctrl+P");
    expect(callsOf(calls, "rebind_hotkey")).toHaveLength(0);
    // Not recording: keys are ignored.
    fireEvent.keyDown(btn, { code: "KeyE", ctrlKey: true });
    expect(callsOf(calls, "rebind_hotkey")).toHaveLength(0);
  });

  test("rejects chords bound to another action without calling the backend", async () => {
    const { user, calls } = await openHotkeys();
    const btn = screen.getByRole("button", { name: /^Open settings F10$/ });
    await user.click(btn);
    fireEvent.keyDown(btn, { code: "KeyD", ctrlKey: true });
    expect(await screen.findByText("This shortcut is already used by another action.")).toBeInTheDocument();
    expect(callsOf(calls, "rebind_hotkey")).toHaveLength(0);
  });

  test("shows backend rebind failures", async () => {
    const { user } = await openHotkeys({ rebind_hotkey: () => fail(ipcError("platform", "grab failed")) });
    const btn = screen.getByRole("button", { name: /^Open settings F10$/ });
    await user.click(btn);
    fireEvent.keyDown(btn, { code: "F9" });
    expect(await screen.findByText("Couldn't bind that shortcut: grab failed")).toBeInTheDocument();
  });

  test("advanced copy toggle", async () => {
    const { user } = await openHotkeys();
    await user.click(screen.getByRole("switch", { name: /Advanced item copy/ }));
    expect(draft().hotkeys.advanced_copy).toBe(true);
  });

  test("clashing hotkeys in loaded settings show a validation error", async () => {
    const s = settings();
    await openHotkeys({
      get_settings: () => ({ ...s, hotkeys: { ...s.hotkeys, open_settings: s.hotkeys.price_check } }),
    });
    expect(screen.getByText("This shortcut is already used by another action.")).toBeInTheDocument();
  });
});

describe("item summary tab", () => {
  async function openSummary(enabled: boolean) {
    const user = userEvent.setup();
    const pob = { ...settings().pob, enabled };
    await mount({ get_settings: () => settings({ pob }), pob_builds: () => pobBuilds() });
    await user.click(screen.getByRole("tab", { name: "Item summary" }));
    return user;
  }
  const sections = () => draft().summary.sections;

  test("orders the sections", async () => {
    const user = await openSummary(true);
    expect(screen.getByText(/^Press Ctrl\+D over an item/)).toBeInTheDocument();
    const names = () => screen.getAllByTestId("summary-section").map((e) => within(e).getByRole("switch"));
    expect(names()[0]).toHaveAccessibleName(/^Compare with build/);
    expect(screen.getByRole("button", { name: "Move Compare with build up" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Move Compare with build down" }));
    expect(sections()).toEqual(["price_check", "compare_build"]);
    expect(names()[0]).toHaveAccessibleName(/^Price check/);
    await user.click(screen.getByRole("button", { name: "Move Compare with build up" }));
    expect(sections()).toEqual(["compare_build", "price_check"]);
  });

  test("turns the listing comparison off", async () => {
    const user = await openSummary(false);
    await user.click(screen.getByRole("switch", { name: /^Compare listings with the checked item/ }));
    expect(draft().summary.compare_listings).toBe(false);
  });

  test("always keeps one section", async () => {
    const user = await openSummary(true);
    const prices = screen.getByRole("switch", { name: /^Price check/ });
    await user.click(screen.getByRole("switch", { name: /^Compare with build/ }));
    expect(sections()).toEqual(["price_check"]);
    expect(prices).toHaveAttribute("aria-disabled", "true");
    expect(screen.queryByRole("button", { name: "Rings" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("switch", { name: /^Compare with build/ }));
    expect(sections()).toEqual(["price_check", "compare_build"]);
  });

  test("chooses the items to compare", async () => {
    const user = await openSummary(true);
    await user.click(screen.getByRole("button", { name: "Rings" }));
    await user.click(screen.getByRole("button", { name: "Charms" }));
    expect(draft().pob.classes).not.toContain("ring");
    expect(draft().pob.classes).toContain("charm");
  });

  test("says what the comparison needs while it is off", async () => {
    await openSummary(false);
    expect(
      screen.getByText('Shown once "Compare items with PoB Redux" is on, in the Path of Building tab.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Rings" })).not.toBeInTheDocument();
  });
});

describe("Path of Building tab", () => {
  async function openTab(handlers: Parameters<typeof setupIpc>[0] = {}) {
    const user = userEvent.setup();
    const utils = await mount({ pob_builds: () => pobBuilds(), ...handlers });
    await user.click(screen.getByRole("tab", { name: "Path of Building" }));
    return { user, ...utils };
  }
  const turnOn = (user: ReturnType<typeof userEvent.setup>) =>
    user.click(screen.getByRole("switch", { name: /^Compare items with PoB Redux/ }));
  const chooseBuild = async (user: ReturnType<typeof userEvent.setup>, name: string) => {
    await user.click(await screen.findByRole("combobox", { name: "Build to compare with" }));
    await user.click(await screen.findByRole("option", { name }));
  };

  test("off by default, and nothing is contacted until it is turned on", async () => {
    const { user, calls } = await openTab();
    expect(screen.getByText(/^Press Ctrl\+B over an item/)).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "MCP server port" })).not.toBeInTheDocument();
    expect(callsOf(calls, "pob_builds")).toHaveLength(0);
    await turnOn(user);
    expect(await screen.findByRole("combobox", { name: "Build to compare with" })).toHaveTextContent(
      "Nightfall (Shadow 65)",
    );
    expect(screen.getByRole("textbox", { name: "MCP server port" })).toHaveValue("7315");
    expect(draft().pob.enabled).toBe(true);
  });

  test("chooses whether both slots are shown in full", async () => {
    const { user } = await openTab();
    await turnOn(user);
    await user.click(screen.getByRole("switch", { name: /^Show both slots in full/ }));
    expect(draft().pob.both_slots).toBe(false);
  });

  test("choosing a build opens it in PoB Redux at once", async () => {
    const builds = pobBuilds();
    const { user, calls } = await openTab({
      pob_builds: () => builds,
      open_pob_build: () => {
        builds.open = { name: "New", level: 1, path: "/builds/New.xml" };
        return true;
      },
    });
    await turnOn(user);
    await chooseBuild(user, "New");
    await waitFor(() =>
      expect(screen.getByRole("combobox", { name: "Build to compare with" })).toHaveTextContent(/^New/),
    );
    expect(callsOf(calls, "open_pob_build").map((c) => c.args)).toEqual([
      { port: 7315, path: "/builds/New.xml", discard: false },
    ]);
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  test("unsaved changes in PoB Redux are only discarded when confirmed", async () => {
    const { user, calls } = await openTab({ open_pob_build: (args) => (args as { discard: boolean }).discard });
    await turnOn(user);
    await chooseBuild(user, "Nightfall endgame (Shadow 92)");
    const dialog = await screen.findByRole("alertdialog", { name: 'Open "Nightfall endgame"?' });
    expect(dialog).toHaveTextContent(/^.*"Nightfall" has changes that aren't saved/);
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());

    await chooseBuild(user, "Nightfall endgame (Shadow 92)");
    await screen.findByRole("alertdialog");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(callsOf(calls, "open_pob_build").map((c) => (c.args as { discard: boolean }).discard)).toEqual([
      false,
      false,
    ]);

    await chooseBuild(user, "Nightfall endgame (Shadow 92)");
    await user.click(await screen.findByRole("button", { name: "Discard and open" }));
    await waitFor(() => expect(callsOf(calls, "open_pob_build")).toHaveLength(4));
    expect(callsOf(calls, "open_pob_build")[3]?.args).toEqual({
      port: 7315,
      path: "/builds/Nightfall endgame.xml",
      discard: true,
    });
  });

  test.each([
    ["a build that was never saved", { name: "Draft", level: 3, path: "" }, "Draft (level 3)"],
    ["no build", null, "No build open"],
  ])("shows %s", async (_, open, text) => {
    const { user } = await openTab({ pob_builds: () => ({ ...pobBuilds(), open }) });
    await turnOn(user);
    expect(await screen.findByRole("combobox", { name: "Build to compare with" })).toHaveTextContent(text);
  });

  test.each([
    ["pob_unavailable", /PoB Redux isn't reachable/],
    ["pob", /Path of Exile 1 build/],
  ])("says why there is no connection (%s)", async (kind, text) => {
    const { user } = await openTab({ pob_builds: () => fail(ipcError(kind, "a Path of Exile 1 build is open")) });
    await turnOn(user);
    expect(await screen.findByText(text)).toBeInTheDocument();
  });

  test("looks for PoB Redux on the port entered", async () => {
    const { user, calls } = await openTab();
    await turnOn(user);
    const port = screen.getByRole("textbox", { name: "MCP server port" });
    await user.clear(port);
    await user.type(port, "7400{Enter}");
    await waitFor(() => expect(callsOf(calls, "pob_builds").at(-1)?.args).toEqual({ port: 7400 }));
    expect(draft().pob.port).toBe(7400);
  });

  test("names the action where its shortcut is not set", async () => {
    const none = { modifiers: [], key: "" };
    const hotkeys = { ...settings().hotkeys, item_summary: none, compare_build: none };
    const { user } = await openTab({ get_settings: () => settings({ hotkeys }) });
    expect(screen.getByText(/^Press "Compare with build" over an item/)).toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Item summary" }));
    expect(screen.getByText(/^Press "Item summary" over an item/)).toBeInTheDocument();
  });

  test("a port outside the range is refused", async () => {
    const { user } = await openTab();
    await turnOn(user);
    act(() => useSettingsStore.getState().update((d) => ({ ...d, pob: { ...d.pob, port: 80 } })));
    expect(await screen.findByText("Enter a whole number between 1024 and 65535.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  test("the compare shortcut is listed only while PoB Redux is on and detected", async () => {
    let found = false;
    const { user } = await openTab({ pob_builds: () => (found ? pobBuilds() : fail(ipcError("pob_unavailable"))) });
    const row = () => screen.queryByText("Compare with build");
    const openHotkeysTab = () => user.click(screen.getByRole("tab", { name: "Hotkeys" }));
    await openHotkeysTab();
    expect(row()).not.toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Path of Building" }));
    await turnOn(user);
    expect(await screen.findByText(/PoB Redux isn't reachable/)).toBeInTheDocument();
    await openHotkeysTab();
    expect(row()).not.toBeInTheDocument();

    found = true;
    await user.click(screen.getByRole("tab", { name: "Path of Building" }));
    await screen.findByRole("combobox", { name: "Build to compare with" });
    await openHotkeysTab();
    expect(row()).toBeInTheDocument();
  });

  test("a clash of only the pinned compare shortcut is shown while PoB Redux is closed", async () => {
    const hotkeys = {
      ...settings().hotkeys,
      price_check: { modifiers: ["ctrl" as const, "alt" as const], key: "KeyB" },
    };
    const { user } = await openTab({
      get_settings: () => settings({ hotkeys }),
      pob_builds: () => fail(ipcError("pob_unavailable")),
    });
    await turnOn(user);
    await user.click(screen.getByRole("tab", { name: "Hotkeys" }));
    expect(screen.getByText("Compare with build")).toBeInTheDocument();
    expect(screen.getByText("This shortcut is already used by another action.")).toBeInTheDocument();
  });

  test("the reason for no connection stays while PoB Redux is polled", async () => {
    let answer = () => {};
    let polls = 0;
    const { user } = await openTab({
      pob_builds: () => {
        if (polls++ === 0) return fail(ipcError("pob_unavailable"));
        return new Promise((_, reject) => {
          answer = () => reject(ipcError("pob_unavailable"));
        });
      },
    });
    await turnOn(user);
    const reason = await screen.findByText(/PoB Redux isn't reachable/);
    await waitFor(() => expect(polls).toBe(2), { timeout: 5000 });
    expect(reason).toBeInTheDocument();
    answer();
  });
});
