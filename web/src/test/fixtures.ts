import type {
  Builds_Serialize,
  Comparison_Serialize,
  Diagnostics_Serialize,
  FilterSet_Serialize,
  IpcError_Serialize,
  ItemCopied_Serialize,
  League_Serialize,
  ListingItem_Serialize,
  ParsedItem_Serialize,
  PriceSummary_Serialize,
  Settings_Serialize,
} from "@src/bindings";

export function parsedItem(overrides: Partial<ParsedItem_Serialize> = {}): ParsedItem_Serialize {
  return {
    class: { type: "helmet" },
    category: "equipment",
    rarity: "rare",
    name: "Doom Visor",
    base_type: "Expert Hunter Hood",
    item_level: 82,
    quality: 20,
    stack_size: null,
    gem_level: null,
    waystone_tier: null,
    area_level: null,
    sockets: 1,
    requirements: { level: 65, str: null, dex: 100, int: null },
    stats: {
      armour: null,
      evasion: 412,
      energy_shield: null,
      spirit: null,
      block_chance: null,
      physical_dps: null,
      elemental_dps: null,
      total_dps: null,
      attacks_per_second: null,
      critical_hit_chance: null,
    },
    properties: [{ name: "Evasion Rating", value: "412", augmented: true }],
    modifiers: [
      {
        text: "+85 to maximum Life",
        template: "+# to maximum Life",
        kind: "explicit",
        values: [85],
        stat_id: "explicit.stat_3299347043",
        advanced: null,
      },
    ],
    corrupted: true,
    unidentified: false,
    mirrored: false,
    sanctified: false,
    note: null,
    advanced: false,
    raw: "Item Class: Helmets\nRarity: Rare\nDoom Visor\nExpert Hunter Hood",
    ...overrides,
  };
}

const range = (enabled = false, min: number | null = null, max: number | null = null) => ({ enabled, min, max });

export function filterSet(overrides: Partial<FilterSet_Serialize> = {}): FilterSet_Serialize {
  return {
    league: "Standard",
    status: "online",
    name: null,
    base_type: "Expert Hunter Hood",
    category: "armour.helmet",
    rarity: "nonunique",
    stats: [
      {
        stat_id: "explicit.stat_3299347043",
        alt_stat_ids: [],
        text: "+85 to maximum Life",
        enabled: true,
        min: 76,
        max: null,
        item_values: [85],
        tiers: [1],
      },
      {
        stat_id: "explicit.stat_4220027924",
        alt_stat_ids: [],
        text: "+32% to Cold Resistance",
        enabled: false,
        min: 28,
        max: null,
        item_values: [32],
        tiers: [],
      },
    ],
    misc: {
      item_level: range(true, 82),
      quality: range(),
      gem_level: range(),
      waystone_tier: range(),
      sockets: range(),
      corrupted: true,
      identified: null,
    },
    widen_pct: 10,
    route: "search",
    unique_candidates: [],
    ...overrides,
  };
}

export function itemCopied(overrides: Partial<ItemCopied_Serialize> = {}): ItemCopied_Serialize {
  return { item: parsedItem(), filters: filterSet(), pinned: false, sections: ["price_check"], ...overrides };
}

export function listingItem(overrides: Partial<ListingItem_Serialize> = {}): ListingItem_Serialize {
  return {
    name: "Foe Crown",
    base_type: "Expert Hunter Hood",
    rarity: "rare",
    properties: [{ name: "Evasion Rating", value: "471", augmented: true }],
    mods: [
      {
        text: "29% increased Evasion Rating",
        stat_id: "explicit.stat_124859000",
        totals: [],
        tiers: ["P3"],
        ranges: [{ min: 27, max: 32 }],
      },
      {
        text: "+97 to maximum Life",
        stat_id: "explicit.stat_3299347043",
        totals: ["pseudo.pseudo_total_life"],
        tiers: ["P6", "P4"],
        ranges: [{ min: 80, max: 104 }],
      },
      {
        text: "15% increased Light Radius",
        stat_id: "explicit.stat_1263695895",
        totals: [],
        tiers: ["S1"],
        ranges: [],
      },
    ],
    corrupted: false,
    unidentified: false,
    ...overrides,
  };
}

export function priceSummary(overrides: Partial<PriceSummary_Serialize> = {}): PriceSummary_Serialize {
  return {
    source: "trade",
    total: 57,
    listings: [
      {
        id: "a1",
        price: { amount: 2, currency: "divine" },
        seller: "ExileOne",
        online: true,
        indexed: "2026-11-05T11:50:00Z",
        item_level: 82,
        stack_size: null,
        whisper: "@ExileOne Hi, I would like to buy your Gale Coil",
        equivalent: null,
        item: listingItem(),
      },
      {
        id: "b2",
        price: { amount: 3.5, currency: "divine" },
        seller: null,
        online: false,
        indexed: "2026-11-04T09:00:00Z",
        item_level: 83,
        stack_size: null,
        whisper: null,
        equivalent: null,
        item: null,
      },
    ],
    min: { amount: 2, currency: "divine" },
    median: { amount: 2.75, currency: "divine" },
    max: { amount: 3.5, currency: "divine" },
    trade_url: "https://www.pathofexile.com/trade2/search/poe2/Standard/abc",
    ...overrides,
  };
}

export function settings(overrides: Partial<Settings_Serialize> = {}): Settings_Serialize {
  return {
    version: 3,
    league: { auto_detect: true, league: "Standard" },
    hotkeys: {
      item_summary: { modifiers: ["ctrl"], key: "KeyD" },
      item_summary_pinned: null,
      price_check: { modifiers: ["ctrl"], key: "KeyP" },
      price_check_pinned: null,
      compare_build: { modifiers: ["ctrl"], key: "KeyB" },
      compare_build_pinned: null,
      pinned_modifier: "alt",
      open_settings: { modifiers: [], key: "F10" },
      open_trade: { modifiers: [], key: "" },
      advanced_copy: false,
    },
    trade: {
      source: "trade",
      sellers: "any",
      listing_count: 20,
      convert_prices: true,
      remember_filters: true,
      widen_pct: 10,
      enable_all_stats: false,
      contact: null,
      poesessid: null,
    },
    overlay: {
      auto_hide_ms: 1500,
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
      results: "above",
      results_overflow: "none",
    },
    chat: { commands: [{ chord: { modifiers: [], key: "F5" }, text: "/hideout", send: true }], game_log: "" },
    stash: { searches: [], ctrl_scroll_tabs: false },
    summary: { sections: ["compare_build", "price_check"], compare_listings: true },
    pob: {
      enabled: false,
      port: 7315,
      classes: [
        "weapon",
        "shield",
        "buckler",
        "focus",
        "quiver",
        "helmet",
        "body_armour",
        "gloves",
        "boots",
        "amulet",
        "ring",
        "belt",
        "jewel",
      ],
      both_slots: true,
    },
    waystone: {
      flags: { "Players have -#% to all maximum Resistances": "danger", "#% increased Pack Size in Map": "good" },
    },
    ui: {
      language: "en",
      theme: "dark",
      palette: "ember",
      start_minimised: false,
      check_updates: true,
      onboarding_done: false,
      autostart: false,
    },
    platform: { backend_override: null },
    ...overrides,
  };
}

export function diagnostics(overrides: Partial<Diagnostics_Serialize> = {}): Diagnostics_Serialize {
  return {
    version: "0.1.0-rc.1",
    os: "macos",
    backend: "macos",
    capabilities: {
      window_tracking: true,
      overlay_always_on_top: true,
      overlay_click_through: false,
      global_hotkeys: true,
      passive_hook: false,
      keystroke_injection: false,
      clipboard: true,
      missing_permissions: ["accessibility", "screen_recording"],
      notes: ["Overlay uses NSPanel"],
    },
    data_version: "0.3.1",
    league: "Standard",
    settings_path: "/Users/exile/Library/Application Support/divvy/settings.toml",
    log_path: null,
    recent_errors: ["trade: 503 Service Unavailable"],
    gnome: false,
    ...overrides,
  };
}

export const leagues: League_Serialize[] = [
  { id: "Standard", realm: "poe2", text: "Standard" },
  { id: "Dawn of the Hunt", realm: "poe2", text: "Dawn of the Hunt" },
];

export function ipcError(kind: string, message = "boom", retry_after_ms: number | null = null): IpcError_Serialize {
  return { kind, message, retry_after_ms };
}

export function pobBuilds(): Builds_Serialize {
  return {
    open: { name: "Nightfall", level: 65, path: "/builds/Nightfall.xml" },
    saved: [
      { path: "/builds/Nightfall.xml", name: "Nightfall", class: "Shadow", level: 65 },
      { path: "/builds/Nightfall endgame.xml", name: "Nightfall endgame", class: "Shadow", level: 92 },
      { path: "/builds/New.xml", name: "New", class: "", level: 0 },
    ],
  };
}

export function comparison(): Comparison_Serialize {
  return {
    build: { name: "Nightfall", level: 65 },
    minions: false,
    slots: [
      {
        slot: "Helmet",
        replaces: "Victory Star, Tribal Mask",
        verdict: "trade_off",
        changes: [
          { stat: "CombinedDPS", from: 9120, to: 8610 },
          { stat: "TotalEHP", from: 4335, to: 4874 },
          { stat: "Life", from: 1106, to: 1191 },
          { stat: "ColdResist", from: 21, to: 53 },
          { stat: "Dex", from: 122, to: 101 },
        ],
        requirements_short: ["level 70"],
        others_short: [
          { slot: "Boots", item: "Anarchy Urge, Steelpoint Shoes", attribute: "Dex", required: 108, have: 101 },
        ],
        not_counted: [],
      },
    ],
  };
}
