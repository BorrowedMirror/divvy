import type { ReactNode } from "react";
import { useEffect, useId, useMemo, useRef, useState } from "react";

import { AlertDialog } from "@base-ui/react/alert-dialog";
import { Slider } from "@base-ui/react/slider";
import { Tabs } from "@base-ui/react/tabs";
import { Toast } from "@base-ui/react/toast";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";

import { BrandMark } from "@components/BrandMark";
import {
  ArrowDownIcon,
  ArrowUpIcon,
  ChatIcon,
  DiamondIcon,
  KeyboardIcon,
  LayersIcon,
  ListIcon,
  MonitorIcon,
  PulseIcon,
  ScaleIcon,
  SlidersIcon,
  TradeIcon,
} from "@components/icons";
import {
  Button,
  CheckboxField,
  ChipToggle,
  IconButton,
  NumberInput,
  Segmented,
  SelectField,
  SwitchField,
} from "@components/ui";
import { keys, useDiagnostics, useLeagues, usePobBuilds, useSaveSettings, useSettingsQuery } from "@hooks/queries";
import { useBackendEvent } from "@hooks/useBackendEvent";
import { useCommand } from "@hooks/useCommand";
import { LANGUAGES } from "@i18n/index";
import {
  MOD_LABEL,
  type NamedHotkey,
  followedChord,
  formatChord,
  hotkeyChord,
  isPinned,
  isUnbound,
  needsPob,
  pinnedOf,
  sameChord,
} from "@lib/chord";
import { cx } from "@lib/cx";
import { toIpcError, unwrap } from "@lib/ipc";
import { PANEL_MAX_HEIGHT, PANEL_WIDTH } from "@lib/panelSize";
import { CLASS_GROUPS, COMPARABLE } from "@lib/pob";
import { HOTKEY_ACTIONS, type ValidationErrors, namedHotkeys, validateSettings } from "@lib/validate";
import { toggleFlag } from "@lib/waystone";
import type {
  BackendKind,
  Builds_Serialize,
  Chord,
  ListingColumn,
  ModFlag,
  OnlineStatus,
  OverlaySide,
  Palette,
  PinnedModifier,
  PriceSourceKind,
  ResultsLayout,
  ResultsOverflow,
  Settings_Serialize,
  SummarySection,
  Theme,
} from "@src/bindings";
import { commands, events } from "@src/bindings";
import { changeCount, isDirty, useSettingsStore } from "@stores/settings";
import { CAPABILITY_KEYS } from "@views/diagnostics/report";
import { HotkeyRecorder, PinnedRecorder } from "@views/settings/HotkeyRecorder";

type Update = (fn: (s: Settings_Serialize) => Settings_Serialize) => void;
type TabProps = { s: Settings_Serialize; update: Update; errors: ValidationErrors };

const TABS = ["general", "hotkeys", "summary", "trade", "pob", "waystones", "overlay", "ingame", "platform"] as const;
const TAB_ICONS: Record<(typeof TABS)[number], () => ReactNode> = {
  general: SlidersIcon,
  hotkeys: KeyboardIcon,
  summary: ListIcon,
  ingame: ChatIcon,
  trade: TradeIcon,
  overlay: LayersIcon,
  pob: ScaleIcon,
  waystones: DiamondIcon,
  platform: MonitorIcon,
};

/** `#/settings?tab=waystones` opens that tab (the panel's "Edit flags" link). */
function initialTab(): (typeof TABS)[number] {
  const tab = new URLSearchParams(window.location.hash.split("?")[1] ?? "").get("tab");
  return (TABS as readonly string[]).includes(tab ?? "") ? (tab as (typeof TABS)[number]) : "general";
}

const LISTING_COLUMNS: ListingColumn[] = ["seller", "item_level", "stock", "listed"];

const SEARCH_INDEX: Record<(typeof TABS)[number], string[]> = {
  general: [
    "settings.language",
    "settings.theme",
    "settings.palette",
    "settings.autostart",
    "settings.startMinimised",
    "settings.checkUpdates",
  ],
  hotkeys: [
    // Listed only while PoB Redux is there.
    ...HOTKEY_ACTIONS.filter((a) => !needsPob(a)).map((a) => `hotkeys.${a}`),
    "hotkeys.hold",
    "hotkeys.advancedCopy",
  ],
  summary: [
    "summary.sections",
    "hotkeys.price_check",
    "hotkeys.compare_build",
    "summary.compareListings",
    "pob.classes",
  ],
  ingame: ["ingame.chat", "ingame.gameLog", "ingame.stash", "ingame.ctrlScroll"],
  trade: [
    "settings.source",
    "settings.leagueAuto",
    "settings.league",
    "settings.sellers",
    "settings.contact",
    "settings.widenPct",
    "settings.enableAllStats",
    "settings.listingCount",
    "settings.rememberFilters",
    "settings.convertPrices",
    "settings.results",
    "settings.resultsPlace",
    "settings.resultsOverflow",
    "settings.groupBySeller",
    "settings.listingColumns",
  ],
  overlay: [
    "settings.side",
    "settings.scale",
    "settings.panelWidth",
    "settings.panelMaxHeight",
    "settings.opacity",
    "settings.backdropDim",
    "settings.autoHide",
    "settings.closePinnedOnGameFocus",
    "settings.readyNotice",
    "settings.itemLinks",
  ],
  pob: ["pob.enable", "pob.port", "pob.build", "pob.bothSlots"],
  waystones: [],
  platform: ["settings.backend"],
};

const SEARCH_CHORD = { modifiers: ["ctrl" as const], key: "KeyK" };

export function SettingsView({ onOpenDiagnostics }: { onOpenDiagnostics?: () => void }) {
  const [tab, setTab] = useState(initialTab);
  // The panel's "Edit flags" link re-opens settings on a tab via the hash.
  useEffect(() => {
    const onHash = () => setTab(initialTab());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);
  const { t } = useTranslation();
  const query = useSettingsQuery();
  const { draft, base, externalChange, load, external, update, discard } = useSettingsStore();
  const save = useSaveSettings();
  const queryClient = useQueryClient();
  const toast = Toast.useToastManager();
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (query.data && useSettingsStore.getState().base === null) load(query.data);
  }, [query.data, load]);
  useBackendEvent(events.settingsChanged, (p) => external(p.settings));

  const errors = useMemo(() => (draft ? validateSettings(draft) : {}), [draft]);
  const invalid = Object.keys(errors).length > 0;
  const dirty = isDirty({ base, draft });
  const changes = changeCount(base, draft);
  const diagnostics = useDiagnostics().data;
  const unavailable = diagnostics ? CAPABILITY_KEYS.filter((k) => !diagnostics.capabilities[k]).length : 0;
  const [search, setSearch] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        searchRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (query.isError) {
    return (
      <Shell>
        <p role="alert" className="p-6 text-bad">
          {t("settings.loadFailed")}
        </p>
      </Shell>
    );
  }
  if (!draft) {
    return (
      <Shell>
        <p className="p-6 text-muted">{t("common.loading")}</p>
      </Shell>
    );
  }

  const onSave = async () => {
    setSaveError(null);
    try {
      const saved = await save.mutateAsync(draft);
      load(saved);
      queryClient.setQueryData(keys.settings, saved);
      toast.add({ title: t("settings.saved"), timeout: 2500 });
    } catch (err) {
      setSaveError(toIpcError(err).message);
    }
  };

  const q = search.trim().toLocaleLowerCase();
  const matches = (tab: (typeof TABS)[number]) =>
    q === "" ? [] : SEARCH_INDEX[tab].map((k) => t(k)).filter((l) => l.toLocaleLowerCase().includes(q));
  const shown = TABS.filter(
    (tab) => q === "" || t(`settings.tabs.${tab}`).toLocaleLowerCase().includes(q) || matches(tab).length > 0,
  );

  return (
    <Shell>
      <Tabs.Root
        orientation="vertical"
        value={tab}
        onValueChange={(v) => setTab(v as (typeof TABS)[number])}
        className="flex min-h-0 flex-1 flex-col sm:flex-row"
      >
        <aside className="flex flex-none flex-col gap-0.5 overflow-y-auto border-line bg-surface p-3 max-sm:border-b sm:w-56 sm:border-r">
          <header className="mb-3 flex items-center gap-2 px-1.5 pt-1">
            <span className="contents [html[data-overlay='0']_&]:hidden">
              <BrandMark size={22} />
            </span>
            <h1 className="text-base font-semibold">{t("settings.title")}</h1>
          </header>
          <label className="mb-3 flex h-8 items-center gap-2 rounded-md border border-line-strong bg-bg px-2.5 text-sm text-muted focus-within:ring-2 focus-within:ring-accent">
            <svg
              width="14"
              height="14"
              viewBox="0 0 16 16"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.6"
              aria-hidden="true"
            >
              <circle cx="7" cy="7" r="4.5" />
              <path d="m10.5 10.5 3 3" />
            </svg>
            <input
              ref={searchRef}
              type="search"
              aria-label={t("settings.search")}
              placeholder={t("settings.search")}
              value={search}
              onChange={(e) => setSearch(e.currentTarget.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape" && search !== "") {
                  e.preventDefault();
                  setSearch("");
                }
              }}
              className="min-w-0 flex-1 bg-transparent text-fg outline-none placeholder:text-muted [&::-webkit-search-cancel-button]:hidden"
            />
            <kbd className="font-mono text-[11px]">{formatChord(SEARCH_CHORD)}</kbd>
          </label>
          <Tabs.List className="flex flex-col gap-0.5" aria-label={t("settings.title")}>
            {shown.length === 0 && <p className="px-2.5 py-1.5 text-xs text-muted">{t("settings.noMatches")}</p>}
            {shown.map((tab) => {
              const Icon = TAB_ICONS[tab];
              const found = matches(tab);
              return (
                <Tabs.Tab
                  key={tab}
                  value={tab}
                  className={cx(
                    "flex min-h-8 items-center gap-2.5 rounded-md px-2.5 py-1.5 text-left text-sm text-muted",
                    "hover:bg-surface-2 hover:text-fg data-[active]:bg-surface-2 data-[active]:font-medium data-[active]:text-fg",
                    "outline-none focus-visible:ring-2 focus-visible:ring-accent",
                  )}
                >
                  <Icon />
                  <span className="flex min-w-0 flex-col">
                    {t(`settings.tabs.${tab}`)}
                    {found.length > 0 && (
                      <span className="truncate text-xs font-normal text-muted">{found.join(" · ")}</span>
                    )}
                  </span>
                </Tabs.Tab>
              );
            })}
          </Tabs.List>
          <div className="flex-1" />
          {onOpenDiagnostics && (
            <div className="mt-3">
              <button
                type="button"
                aria-label={t("diagnostics.title")}
                aria-describedby={diagnostics ? "diagnostics-summary" : undefined}
                className={cx(
                  "flex min-h-8 w-full items-center gap-2.5 rounded-md px-2.5 py-1.5 text-left text-sm text-muted",
                  "hover:bg-surface-2 hover:text-fg outline-none focus-visible:ring-2 focus-visible:ring-accent",
                )}
                onClick={onOpenDiagnostics}
              >
                <PulseIcon />
                <span className="flex min-w-0 flex-col">
                  {t("diagnostics.title")}
                  {diagnostics && (
                    <span id="diagnostics-summary" className="flex items-center gap-1.5 text-xs">
                      <span
                        className={cx("h-1.5 w-1.5 shrink-0 rounded-full", unavailable ? "bg-warn-dot" : "bg-good-dot")}
                        aria-hidden="true"
                      />
                      {unavailable ? t("diagnostics.unavailable", { count: unavailable }) : t("diagnostics.allGood")}
                    </span>
                  )}
                </span>
              </button>
            </div>
          )}
        </aside>
        <div className="min-w-0 flex-1 overflow-y-auto p-6 [scrollbar-gutter:stable]">
          {externalChange && (
            <div
              role="status"
              className="mb-4 flex items-center justify-between rounded-md border border-accent/40 bg-accent/10 p-2 text-sm"
            >
              {t("settings.externalChange")}
              <Button onClick={discard}>{t("settings.reload")}</Button>
            </div>
          )}
          <h2 className="mb-4 text-lg font-semibold tracking-tight">{t(`settings.tabs.${tab}`)}</h2>
          <Tabs.Panel value="general">
            <GeneralTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="hotkeys">
            <HotkeysTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="summary">
            <SummaryTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="ingame">
            <InGameTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="trade">
            <TradeTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="overlay">
            <OverlayTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="pob">
            <PobTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="waystones">
            <WaystonesTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
          <Tabs.Panel value="platform">
            <PlatformTab s={draft} update={update} errors={errors} />
          </Tabs.Panel>
        </div>
      </Tabs.Root>
      <footer className="sticky bottom-0 flex items-center justify-end gap-2 border-t border-line bg-surface px-6 py-3">
        <div className="mr-auto flex min-w-0 items-center gap-4">
          {diagnostics && <span className="font-mono text-xs text-muted">v{diagnostics.version}</span>}
          {dirty && !invalid && !saveError && (
            <p className="flex items-center gap-2 text-sm text-muted" role="status">
              <span className="h-1.5 w-1.5 rounded-full bg-accent" aria-hidden="true" />
              {t("settings.unsaved", { count: Math.max(changes, 1) })}
            </p>
          )}
          {invalid && (
            <p className="text-sm text-bad" role="alert">
              {t("settings.fixErrors")}
            </p>
          )}
          {saveError && (
            <p className="text-sm text-bad" role="alert">
              {t("settings.saveFailed", { message: saveError })}
            </p>
          )}
        </div>
        <Button onClick={discard} disabled={!dirty || save.isPending}>
          {t("settings.discard")}
        </Button>
        <Button variant="primary" onClick={() => void onSave()} disabled={!dirty || invalid || save.isPending}>
          {save.isPending ? t("settings.saving") : t("settings.save")}
        </Button>
      </footer>
    </Shell>
  );
}

function Shell({ children }: { children: ReactNode }) {
  return (
    <div data-testid="settings-root" className="flex min-h-screen w-full flex-col bg-bg text-fg">
      {children}
    </div>
  );
}

function Group({ title, children }: { title?: string; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={title ? id : undefined} className="flex flex-col gap-2">
      {title && (
        <h3 id={id} className="text-xs font-medium text-muted">
          {title}
        </h3>
      )}
      <div className="divide-y divide-line rounded-lg border border-line bg-surface">{children}</div>
    </section>
  );
}

/** A control without an id (a segmented control or a set of checkboxes) names itself, so the
 * label is plain text. */
function Row({
  label,
  htmlFor,
  description,
  error,
  fit,
  children,
}: {
  label: string;
  htmlFor?: string;
  description?: string;
  error?: string;
  fit?: boolean;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const Label = htmlFor ? "label" : "span";
  return (
    <div className="flex flex-col gap-1 px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Label htmlFor={htmlFor} className="text-sm font-medium">
            {label}
          </Label>
          {description && <p className="text-xs text-muted">{description}</p>}
        </div>
        <div className={fit ? "flex shrink-0 flex-wrap justify-end gap-x-4 gap-y-1.5" : "w-56 shrink-0"}>
          {children}
        </div>
      </div>
      {error && (
        <p className="text-right text-xs text-bad" role="alert">
          {t(error)}
        </p>
      )}
    </div>
  );
}

const groups = "flex flex-col gap-6";

function GeneralTab({ s, update }: TabProps) {
  const { t } = useTranslation();
  return (
    <div className={groups}>
      <Group title={t("settings.groups.appearance")}>
        <Row label={t("settings.language")} htmlFor="set-language">
          <SelectField
            id="set-language"
            label={t("settings.language")}
            hideLabel
            value={s.ui.language}
            options={LANGUAGES.map((l) => ({ value: l.code, label: l.name }))}
            onChange={(language) => update((d) => ({ ...d, ui: { ...d.ui, language } }))}
          />
        </Row>
        <Row label={t("settings.theme")} fit>
          <Segmented<Theme>
            label={t("settings.theme")}
            value={s.ui.theme}
            options={(["system", "dark", "light"] as const).map((v) => ({ value: v, label: t(`theme.${v}`) }))}
            onChange={(theme) => update((d) => ({ ...d, ui: { ...d.ui, theme } }))}
          />
        </Row>
        <Row label={t("settings.palette")} htmlFor="set-palette">
          <SelectField<Palette>
            id="set-palette"
            label={t("settings.palette")}
            hideLabel
            value={s.ui.palette}
            options={(["ember", "graphite", "abyss"] as const).map((v) => ({ value: v, label: t(`palette.${v}`) }))}
            onChange={(palette) => update((d) => ({ ...d, ui: { ...d.ui, palette } }))}
          />
        </Row>
      </Group>
      <Group title={t("settings.groups.startup")}>
        <SwitchField
          label={t("settings.autostart")}
          checked={s.ui.autostart}
          onChange={(autostart) => update((d) => ({ ...d, ui: { ...d.ui, autostart } }))}
        />
        <SwitchField
          label={t("settings.startMinimised")}
          checked={s.ui.start_minimised}
          onChange={(start_minimised) => update((d) => ({ ...d, ui: { ...d.ui, start_minimised } }))}
        />
        <SwitchField
          label={t("settings.checkUpdates")}
          description={t("settings.checkUpdatesHelp")}
          checked={s.ui.check_updates}
          onChange={(check_updates) => update((d) => ({ ...d, ui: { ...d.ui, check_updates } }))}
        />
      </Group>
    </div>
  );
}

function HotkeysTab({ s, update, errors }: TabProps) {
  const { t } = useTranslation();
  // rebind_hotkey validates, persists and emits settings-changed, so apply it to base too.
  const persisted = useSettingsStore((st) => st.persisted);
  const { data: builds } = usePobBuilds(s.pob.port, s.pob.enabled && !errors["pob.port"]);
  const pobDetected =
    builds?.status === "ok" || (builds?.status === "error" && builds.error.kind !== "pob_unavailable");
  const rows = namedHotkeys(s).filter(
    (a) => !isPinned(a) && (!needsPob(a) || pobDetected || [a, pinnedOf(a)].some((x) => errors[`hotkeys.${x}`])),
  );
  const base = useSettingsStore((st) => st.base) ?? s;
  // The other hotkeys' chords; a pinned one that follows this hotkey changes with it.
  const others = (action: NamedHotkey) => {
    const pinned = pinnedOf(action);
    return allChords(s, (a) => a !== action && !(a === pinned && s.hotkeys[pinned] === null));
  };
  const bound = (action: NamedHotkey, chord: Chord | null) =>
    persisted((d) => ({ ...d, hotkeys: { ...d.hotkeys, [action]: chord } }));
  const row = (action: NamedHotkey) => {
    const pinned = pinnedOf(action);
    return (
      <HotkeyRecorder
        key={action}
        className="px-4 py-2.5"
        action={action}
        chord={hotkeyChord(s.hotkeys, action)}
        others={others(action)}
        error={errors[`hotkeys.${action}`]}
        onBound={(chord) => bound(action, chord)}
      >
        {pinned && (
          <PinnedRecorder
            action={pinned}
            chord={hotkeyChord(s.hotkeys, pinned)}
            follows={s.hotkeys[pinned] === null}
            others={others(pinned)}
            error={errors[`hotkeys.${pinned}`]}
            // As the backend does, which has the saved modifier.
            onBound={(chord) => bound(pinned, sameChord(chord, followedChord(base.hotkeys, pinned)) ? null : chord)}
          />
        )}
      </HotkeyRecorder>
    );
  };
  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-muted">{t("hotkeys.help")}</p>
      <Group>
        {rows.filter((a) => pinnedOf(a)).map(row)}
        <Row label={t("hotkeys.hold")} description={t("hotkeys.holdHelp")} fit>
          <Segmented<PinnedModifier>
            label={t("hotkeys.hold")}
            value={s.hotkeys.pinned_modifier}
            options={[
              { value: "off", label: t("hotkeys.holdOff") },
              { value: "alt", label: MOD_LABEL.alt },
              { value: "shift", label: MOD_LABEL.shift },
            ]}
            onChange={(pinned_modifier) => update((d) => ({ ...d, hotkeys: { ...d.hotkeys, pinned_modifier } }))}
          />
        </Row>
        {rows.filter((a) => !pinnedOf(a)).map(row)}
        <SwitchField
          label={t("hotkeys.advancedCopy")}
          description={t("hotkeys.advancedCopyHelp")}
          checked={s.hotkeys.advanced_copy}
          onChange={(advanced_copy) => update((d) => ({ ...d, hotkeys: { ...d.hotkeys, advanced_copy } }))}
        />
      </Group>
    </div>
  );
}

/** Every hotkey chord in the settings, for clash checks. */
function allChords(s: Settings_Serialize, include: (a: NamedHotkey) => boolean = () => true): Chord[] {
  return [
    ...namedHotkeys(s)
      .filter(include)
      .map((a) => hotkeyChord(s.hotkeys, a)),
    ...s.chat.commands.map((c) => c.chord),
    ...s.stash.searches.map((c) => c.chord),
  ];
}

function InGameTab({ s, update, errors }: TabProps) {
  const { t } = useTranslation();
  const chords = allChords(s);
  const others = (mine: Chord) => {
    const i = chords.indexOf(mine);
    return chords.filter((_, j) => j !== i);
  };
  const setChat = (commands: Settings_Serialize["chat"]["commands"]) =>
    update((d) => ({ ...d, chat: { ...d.chat, commands } }));
  const gameLog = useQuery({
    queryKey: ["gameLog", s.chat.game_log],
    queryFn: () => commands.findGameLog(s.chat.game_log),
  });
  const setStash = (patch: Partial<Settings_Serialize["stash"]>) =>
    update((d) => ({ ...d, stash: { ...d.stash, ...patch } }));
  const input =
    "min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-2 py-1 font-mono text-sm outline-none focus-visible:ring-2 focus-visible:ring-accent";
  return (
    <div className={groups}>
      <section aria-labelledby="chat-heading" className="flex flex-col gap-2">
        <h3 id="chat-heading" className="text-xs font-medium text-muted">
          {t("ingame.chat")}
        </h3>
        <p className="text-xs text-muted">{t("ingame.chatHelp")}</p>
        <dl
          className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 rounded-md border border-line bg-surface-2 px-3 py-2 text-xs"
          aria-label={t("ingame.placeholders")}
        >
          <dt className="font-mono text-accent">@last</dt>
          <dd className="text-muted">{t("ingame.placeholderLast")}</dd>
          <dt className="font-mono text-accent">@area</dt>
          <dd className="text-muted">{t("ingame.placeholderArea")}</dd>
        </dl>
        <div className="divide-y divide-line rounded-lg border border-line bg-surface">
          {s.chat.commands.map((c, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: editable rows have no id; the position is their identity.
            <div key={i} className="flex flex-wrap items-center gap-2 px-4 py-2" data-testid="chat-command">
              <input
                aria-label={t("ingame.commandText", { n: i + 1 })}
                className={input}
                value={c.text}
                onChange={(e) =>
                  setChat(s.chat.commands.map((x, j) => (j === i ? { ...x, text: e.currentTarget.value } : x)))
                }
              />
              <CheckboxField
                label={t("ingame.send")}
                checked={c.send}
                onChange={(send) => setChat(s.chat.commands.map((x, j) => (j === i ? { ...x, send } : x)))}
              />
              <HotkeyRecorder
                action={{ chat: i }}
                id={`chat-${i}`}
                draft
                label={t("ingame.commandHotkey", { n: i + 1 })}
                chord={c.chord}
                others={others(c.chord)}
                error={errors[`chat.commands[${i}]`]}
                onBound={(chord) => setChat(s.chat.commands.map((x, j) => (j === i ? { ...x, chord } : x)))}
              />
              <Button
                aria-label={t("ingame.remove", { what: c.text || t("ingame.chat") })}
                onClick={() => setChat(s.chat.commands.filter((_, j) => j !== i))}
              >
                ×
              </Button>
            </div>
          ))}
          <div className="px-4 py-3">
            <Button
              disabled={s.chat.commands.length >= 20}
              onClick={() =>
                setChat([...s.chat.commands, { chord: { modifiers: [], key: "" }, text: "/", send: true }])
              }
            >
              {t("ingame.addCommand")}
            </Button>
          </div>
        </div>
        <div className="divide-y divide-line rounded-lg border border-line bg-surface">
          <div className="flex flex-col gap-1.5 px-4 py-3">
            <label className="flex flex-col gap-1.5 text-sm font-medium">
              {t("ingame.gameLog")}
              <input
                className={input}
                value={s.chat.game_log}
                placeholder={t("ingame.gameLogAuto")}
                spellCheck={false}
                onChange={(e) => {
                  const game_log = e.currentTarget.value;
                  update((d) => ({ ...d, chat: { ...d.chat, game_log } }));
                }}
              />
            </label>
            <p className="text-xs text-muted" data-testid="game-log-status">
              {gameLog.data
                ? t("ingame.gameLogFound", { path: gameLog.data })
                : gameLog.isSuccess
                  ? t("ingame.gameLogMissing")
                  : null}
            </p>
          </div>
        </div>
      </section>
      <section aria-labelledby="stash-heading" className="flex flex-col gap-2">
        <h3 id="stash-heading" className="text-xs font-medium text-muted">
          {t("ingame.stash")}
        </h3>
        <p className="text-xs text-muted">{t("ingame.stashHelp")}</p>
        <div className="divide-y divide-line rounded-lg border border-line bg-surface">
          {s.stash.searches.map((c, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: editable rows have no id; the position is their identity.
            <div key={i} className="flex flex-wrap items-center gap-2 px-4 py-2" data-testid="stash-search">
              <input
                aria-label={t("ingame.searchText", { n: i + 1 })}
                className={input}
                value={c.text}
                onChange={(e) =>
                  setStash({
                    searches: s.stash.searches.map((x, j) => (j === i ? { ...x, text: e.currentTarget.value } : x)),
                  })
                }
              />
              <HotkeyRecorder
                action={{ stash_search: i }}
                id={`stash-${i}`}
                draft
                label={t("ingame.searchHotkey", { n: i + 1 })}
                chord={c.chord}
                others={others(c.chord)}
                error={errors[`stash.searches[${i}]`]}
                onBound={(chord) =>
                  setStash({ searches: s.stash.searches.map((x, j) => (j === i ? { ...x, chord } : x)) })
                }
              />
              <Button
                aria-label={t("ingame.remove", { what: c.text || t("ingame.stash") })}
                onClick={() => setStash({ searches: s.stash.searches.filter((_, j) => j !== i) })}
              >
                ×
              </Button>
            </div>
          ))}
          <div className="px-4 py-3">
            <Button
              disabled={s.stash.searches.length >= 20}
              onClick={() =>
                setStash({ searches: [...s.stash.searches, { chord: { modifiers: [], key: "" }, text: "" }] })
              }
            >
              {t("ingame.addSearch")}
            </Button>
          </div>
          <SwitchField
            label={t("ingame.ctrlScroll")}
            description={t("ingame.ctrlScrollHelp")}
            checked={s.stash.ctrl_scroll_tabs}
            onChange={(ctrl_scroll_tabs) => setStash({ ctrl_scroll_tabs })}
          />
        </div>
      </section>
    </div>
  );
}

function TradeTab({ s, update, errors }: TabProps) {
  const { t } = useTranslation();
  const leagues = useLeagues();
  const leagueOptions = (leagues.data ?? []).map((l) => ({ value: l.id, label: l.text ?? l.id }));
  const current = s.league.league;
  if (current && !leagueOptions.some((o) => o.value === current))
    leagueOptions.unshift({ value: current, label: current });
  const [forgot, setForgot] = useState(false);
  const setTrade = (patch: Partial<Settings_Serialize["trade"]>) =>
    update((d) => ({ ...d, trade: { ...d.trade, ...patch } }));

  const setOverlay = (patch: Partial<Settings_Serialize["overlay"]>) =>
    update((d) => ({ ...d, overlay: { ...d.overlay, ...patch } }));

  return (
    <div className={groups}>
      <Group title={t("settings.groups.source")}>
        <Row label={t("settings.source")} htmlFor="set-source">
          <SelectField<PriceSourceKind>
            id="set-source"
            label={t("settings.source")}
            hideLabel
            value={s.trade.source}
            options={(["trade", "poe_ninja", "poe2_scout"] as const).map((v) => ({
              value: v,
              label: t(`source.${v}`),
            }))}
            onChange={(source) => setTrade({ source })}
          />
        </Row>
        <SwitchField
          label={t("settings.leagueAuto")}
          checked={s.league.auto_detect}
          onChange={(auto_detect) => update((d) => ({ ...d, league: { ...d.league, auto_detect } }))}
        />
        <Row label={t("settings.league")} htmlFor="set-league" error={errors["league.league"]}>
          {leagues.isError ? (
            <p className="text-xs text-bad" role="alert">
              {t("settings.leaguesFailed", { message: leagues.error.message })}
            </p>
          ) : (
            <SelectField
              id="set-league"
              label={t("settings.league")}
              hideLabel
              disabled={s.league.auto_detect || leagueOptions.length === 0}
              value={current ?? ""}
              options={leagueOptions}
              onChange={(league) => update((d) => ({ ...d, league: { ...d.league, league } }))}
            />
          )}
        </Row>
        <Row label={t("settings.sellers")} fit>
          <Segmented<OnlineStatus>
            label={t("settings.sellers")}
            value={s.trade.sellers}
            options={(["securable", "online", "any"] as const).map((v) => ({ value: v, label: t(`status.${v}`) }))}
            onChange={(sellers) => setTrade({ sellers })}
          />
        </Row>
        <Row
          label={t("settings.contact")}
          htmlFor="contact"
          description={t("settings.contactHelp")}
          error={errors["trade.contact"]}
        >
          <input
            id="contact"
            type="email"
            aria-invalid={Boolean(errors["trade.contact"]) || undefined}
            placeholder="you@example.com"
            value={s.trade.contact ?? ""}
            onChange={(e) => setTrade({ contact: e.target.value === "" ? null : e.target.value })}
            className={cx(
              "w-full rounded-md border bg-bg px-2 py-1 text-sm outline-none focus-visible:ring-2 focus-visible:ring-accent",
              errors["trade.contact"] ? "border-bad" : "border-line-strong",
            )}
          />
        </Row>
      </Group>
      <Group title={t("settings.groups.search")}>
        <Row label={t("settings.widenPct")} htmlFor="set-widen" error={errors["trade.widen_pct"]}>
          <NumberInput
            id="set-widen"
            label={t("settings.widenPct")}
            value={s.trade.widen_pct}
            step={1}
            invalid={Boolean(errors["trade.widen_pct"])}
            onChange={(widen_pct) => widen_pct !== null && setTrade({ widen_pct })}
          />
        </Row>
        <SwitchField
          label={t("settings.enableAllStats")}
          checked={s.trade.enable_all_stats}
          onChange={(enable_all_stats) => setTrade({ enable_all_stats })}
        />
        <Row label={t("settings.listingCount")} htmlFor="set-listing-count">
          <SelectField<string>
            id="set-listing-count"
            label={t("settings.listingCount")}
            hideLabel
            value={String(s.trade.listing_count)}
            options={["10", "20", "40", "60", "100"].map((v) => ({ value: v, label: v }))}
            onChange={(v) => setTrade({ listing_count: Number(v) })}
          />
        </Row>
        <SwitchField
          label={t("settings.rememberFilters")}
          description={t("settings.rememberFiltersHelp")}
          checked={s.trade.remember_filters}
          onChange={(remember_filters) => setTrade({ remember_filters })}
        />
        <div className="flex items-center justify-end gap-3 px-4 py-3">
          {forgot && (
            <span role="status" className="text-xs text-good">
              {t("settings.forgotFilters")}
            </span>
          )}
          <Button
            onClick={async () => {
              const res = await commands.clearFilterMemory();
              if (res.status === "ok") setForgot(true);
            }}
          >
            {t("settings.forgetFilters")}
          </Button>
        </div>
        <SwitchField
          label={t("settings.convertPrices")}
          description={t("settings.convertPricesHelp")}
          checked={s.trade.convert_prices}
          onChange={(convert_prices) => setTrade({ convert_prices })}
        />
      </Group>
      <Group title={t("settings.results")}>
        <Row label={t("settings.resultsPlace")} fit>
          <Segmented<ResultsLayout>
            label={t("settings.resultsPlace")}
            value={s.overlay.results}
            options={(["above", "below", "left", "right"] as const).map((v) => ({
              value: v,
              label: t(`resultsLayout.${v}`),
            }))}
            onChange={(results) => setOverlay({ results })}
          />
        </Row>
        {(s.overlay.results === "above" || s.overlay.results === "below") && (
          <Row
            label={t("settings.resultsOverflow")}
            htmlFor="set-results-overflow"
            description={t("settings.resultsOverflowHelp")}
          >
            <SelectField<ResultsOverflow>
              id="set-results-overflow"
              label={t("settings.resultsOverflow")}
              hideLabel
              value={s.overlay.results_overflow}
              options={(["none", "left", "right"] as const).map((v) => ({
                value: v,
                label: t(`resultsOverflow.${v}`),
              }))}
              onChange={(results_overflow) => setOverlay({ results_overflow })}
            />
          </Row>
        )}
        <SwitchField
          label={t("settings.groupBySeller")}
          checked={s.overlay.group_by_seller}
          onChange={(group_by_seller) => setOverlay({ group_by_seller })}
        />
        <Row label={t("settings.listingColumns")} fit>
          <fieldset aria-label={t("settings.listingColumns")} className="flex flex-wrap justify-end gap-1.5">
            {LISTING_COLUMNS.map((c) => (
              <ChipToggle
                key={c}
                label={t(`results.column.${c}`)}
                pressed={s.overlay.listing_columns.includes(c)}
                onChange={(on) =>
                  setOverlay({
                    listing_columns: on
                      ? LISTING_COLUMNS.filter((x) => x === c || s.overlay.listing_columns.includes(x))
                      : s.overlay.listing_columns.filter((x) => x !== c),
                  })
                }
              />
            ))}
          </fieldset>
        </Row>
      </Group>
    </div>
  );
}

const DEFAULT_DANGERS = [
  "Players have -#% to all maximum Resistances",
  "Players have #% less Recovery Rate of Life and Energy Shield",
  "Monsters fire # additional Projectiles",
];
const GROUPS = ["player", "monster", "area"] as const;
const CHOICES = ["danger", "warn", "good", null] as const;

function WaystonesTab({ s, update }: TabProps) {
  const { t } = useTranslation();
  const catalog = useQuery({
    queryKey: ["waystoneMods"],
    queryFn: async () => unwrap(await commands.waystoneMods()),
    staleTime: Infinity,
  });
  const [query, setQuery] = useState("");
  const flags = s.waystone.flags;
  const setFlags = (next: Record<string, ModFlag>) => update((d) => ({ ...d, waystone: { flags: next } }));
  const known = new Set((catalog.data ?? []).map((m) => m.text));
  const q = query.trim().toLowerCase();
  const matches = (text: string) => q === "" || text.toLowerCase().includes(q);
  const others = Object.keys(flags).filter((k) => !known.has(k) && matches(k));
  const count = (f: ModFlag) => Object.values(flags).filter((v) => v === f).length;
  const preset = (name: string) => {
    if (name === "choose") return;
    if (name === "dangers")
      setFlags({
        ...Object.fromEntries(Object.entries(flags).filter(([, v]) => v)),
        ...Object.fromEntries(DEFAULT_DANGERS.map((m) => [m, "danger" as const])),
      });
    if (name === "clear") setFlags({});
  };
  const row = (text: string) => (
    <li
      key={text}
      className="grid grid-cols-[minmax(0,1fr)_17rem] items-center gap-3 border-t border-line/60 px-3 py-1.5"
      data-testid="waystone-catalog-row"
    >
      <span className="text-sm">{text}</span>
      <div
        role="radiogroup"
        aria-label={t("waystone.flagFor", { mod: text })}
        className="grid grid-cols-4 overflow-hidden rounded-md border border-line-strong text-xs"
      >
        {CHOICES.map((c) => {
          const on = (flags[text] ?? null) === c;
          return (
            // biome-ignore lint/a11y/useSemanticElements: a segmented control of buttons styled as one bar.
            <button
              key={c ?? "off"}
              type="button"
              role="radio"
              aria-checked={on}
              onClick={() => setFlags(toggleFlag(flags, text, c))}
              className={cx(
                "py-1 outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-inset",
                !on && "text-muted hover:text-fg",
                on && c === "danger" && "bg-bad/25 font-semibold text-bad",
                on && c === "warn" && "bg-warn/25 font-semibold text-warn",
                on && c === "good" && "bg-good/25 font-semibold text-good",
                on && c === null && "bg-surface-3 font-semibold text-fg",
              )}
            >
              {c ? t(`waystone.flag.${c}`) : t("waystone.flag.ignore")}
            </button>
          );
        })}
      </div>
    </li>
  );
  return (
    <div className="flex flex-col gap-3" data-testid="waystones-tab">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted">{t("waystone.help")}</p>
        <SelectField<string>
          id="waystone-preset"
          label={t("waystone.preset")}
          value="choose"
          options={[
            { value: "choose", label: t("waystone.preset") },
            { value: "dangers", label: t("waystone.presets.dangers") },
            { value: "clear", label: t("waystone.presets.clear") },
          ]}
          onChange={preset}
        />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <input
          id="waystone-search"
          type="search"
          aria-label={t("waystone.search")}
          placeholder={t("waystone.searchPlaceholder", { count: catalog.data?.length ?? 0 })}
          value={query}
          onChange={(e) => setQuery(e.currentTarget.value)}
          className="min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-3 py-1.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-accent"
        />
        <span className="flex gap-1.5 text-xs" data-testid="waystone-counts">
          <span className="rounded-full bg-bad/15 px-2 py-1 text-bad">
            {t("waystone.count.danger", { count: count("danger") })}
          </span>
          <span className="rounded-full bg-warn/15 px-2 py-1 text-warn">
            {t("waystone.count.warn", { count: count("warn") })}
          </span>
          <span className="rounded-full bg-good/15 px-2 py-1 text-good">
            {t("waystone.count.good", { count: count("good") })}
          </span>
        </span>
      </div>
      <div className="max-h-[26rem] overflow-y-auto rounded-lg border border-line bg-surface">
        {GROUPS.map((g) => {
          const items = (catalog.data ?? []).filter((m) => m.group === g && matches(m.text));
          if (items.length === 0) return null;
          return (
            <section key={g} aria-labelledby={`waystone-group-${g}`}>
              <h3 id={`waystone-group-${g}`} className="bg-surface-2 px-3 py-1.5 text-xs font-medium text-muted">
                {t(`waystone.group.${g}`)}
              </h3>
              <ul>{items.map((m) => row(m.text))}</ul>
            </section>
          );
        })}
        {others.length > 0 && (
          <section aria-labelledby="waystone-group-other">
            <h3 id="waystone-group-other" className="bg-surface-2 px-3 py-1.5 text-xs font-medium text-muted">
              {t("waystone.group.other")}
            </h3>
            <ul>{others.map(row)}</ul>
          </section>
        )}
      </div>
      <p className="text-xs text-muted">{t("waystone.footnote")}</p>
    </div>
  );
}

function OverlayTab({ s, update, errors }: TabProps) {
  const { t } = useTranslation();
  const setOverlay = (patch: Partial<Settings_Serialize["overlay"]>) =>
    update((d) => ({ ...d, overlay: { ...d.overlay, ...patch } }));
  return (
    <div className={groups}>
      <Group title={t("settings.groups.placement")}>
        <Row label={t("settings.side")} htmlFor="set-side">
          <SelectField<OverlaySide>
            id="set-side"
            label={t("settings.side")}
            hideLabel
            value={s.overlay.side}
            options={(["cursor", "left", "right", "last"] as const).map((v) => ({ value: v, label: t(`side.${v}`) }))}
            onChange={(side) => setOverlay({ side })}
          />
        </Row>
        <Row label={t("settings.scale")} fit>
          <Segmented<string>
            label={t("settings.scale")}
            value={String(s.overlay.scale)}
            options={["0.75", "0.9", "1", "1.1", "1.25", "1.5"].map((v) => ({
              value: v,
              label: `${Math.round(Number(v) * 100)}%`,
            }))}
            onChange={(v) => setOverlay({ scale: Number(v) })}
          />
        </Row>
        <Row label={t("settings.panelWidth")} htmlFor="set-panel-width" error={errors["overlay.width"]}>
          <NumberInput
            id="set-panel-width"
            label={t("settings.panelWidth")}
            value={s.overlay.width}
            min={PANEL_WIDTH.min}
            max={PANEL_WIDTH.max}
            step={20}
            invalid={Boolean(errors["overlay.width"])}
            onChange={(width) => width !== null && setOverlay({ width })}
          />
        </Row>
        <Row
          label={t("settings.panelMaxHeight")}
          htmlFor="set-panel-max-height"
          description={t("settings.panelMaxHeightHelp")}
          error={errors["overlay.max_height"]}
        >
          <NumberInput
            id="set-panel-max-height"
            label={t("settings.panelMaxHeight")}
            value={s.overlay.max_height || null}
            min={PANEL_MAX_HEIGHT.min}
            max={PANEL_MAX_HEIGHT.max}
            step={20}
            placeholder={t("settings.fitToScreen")}
            invalid={Boolean(errors["overlay.max_height"])}
            onChange={(v) => setOverlay({ max_height: v ?? 0 })}
          />
        </Row>
        <Row label={t("settings.opacity")} error={errors["overlay.opacity"]}>
          <Slider.Root
            value={Math.round((s.overlay.opacity ?? 1) * 100)}
            min={10}
            max={100}
            step={5}
            onValueChange={(v) => setOverlay({ opacity: (v as number) / 100 })}
            className="flex items-center gap-3"
          >
            <Slider.Control className="flex h-5 flex-1 cursor-pointer touch-none items-center">
              <Slider.Track className="h-1 w-full rounded-full bg-surface-3">
                <Slider.Indicator className="rounded-full bg-accent-fill" />
                <Slider.Thumb
                  aria-label={t("settings.opacity")}
                  getAriaValueText={(_, v) => `${v}%`}
                  className="h-3.5 w-3.5 rounded-full bg-fg shadow-[0_0_0_3px_var(--k-surface)] outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                />
              </Slider.Track>
            </Slider.Control>
            <Slider.Value className="w-10 text-right font-mono text-sm tabular-nums">{(_, v) => `${v}%`}</Slider.Value>
          </Slider.Root>
        </Row>
        <Row label={t("settings.backdropDim")} fit>
          <Segmented<string>
            label={t("settings.backdropDim")}
            value={String(s.overlay.backdrop_dim)}
            options={(
              [
                ["0", "none"],
                ["0.3", "light"],
                ["0.6", "medium"],
                ["0.8", "strong"],
              ] as const
            ).map(([v, k]) => ({ value: v, label: t(`dim.${k}`) }))}
            onChange={(v) => setOverlay({ backdrop_dim: Number(v) })}
          />
        </Row>
      </Group>
      <Group title={t("settings.groups.behaviour")}>
        <Row label={t("settings.autoHide")} htmlFor="set-autohide" error={errors["overlay.auto_hide_ms"]}>
          <NumberInput
            id="set-autohide"
            label={t("settings.autoHide")}
            value={s.overlay.auto_hide_ms}
            step={100}
            invalid={Boolean(errors["overlay.auto_hide_ms"])}
            onChange={(auto_hide_ms) => auto_hide_ms !== null && setOverlay({ auto_hide_ms })}
          />
        </Row>
        <SwitchField
          label={t("settings.closePinnedOnGameFocus")}
          checked={s.overlay.close_pinned_on_game_focus}
          onChange={(close_pinned_on_game_focus) => setOverlay({ close_pinned_on_game_focus })}
        />
        <SwitchField
          label={t("settings.readyNotice")}
          checked={s.overlay.ready_notice}
          onChange={(ready_notice) => setOverlay({ ready_notice })}
        />
      </Group>
      <Group title={t("settings.groups.content")}>
        <Row label={t("settings.itemLinks")} fit>
          <fieldset aria-label={t("settings.itemLinks")} className="flex flex-wrap justify-end gap-1.5">
            {(["poe2db", "wiki", "craft_of_exile"] as const).map((site) => (
              <ChipToggle
                key={site}
                label={t(`links.${site}`)}
                pressed={s.overlay.links[site]}
                onChange={(on) => setOverlay({ links: { ...s.overlay.links, [site]: on } })}
              />
            ))}
          </fieldset>
        </Row>
      </Group>
    </div>
  );
}

const SUMMARY_SECTIONS: SummarySection[] = ["price_check", "compare_build"];

function SummaryTab({ s, update }: TabProps) {
  const { t } = useTranslation();
  const { sections } = s.summary;
  const setSections = (next: SummarySection[]) => update((d) => ({ ...d, summary: { ...d.summary, sections: next } }));
  const swap = (i: number, j: number) =>
    setSections(sections.map((x, k) => (k === i ? sections[j] : k === j ? sections[i] : x) ?? x));
  const { classes } = s.pob;
  const setClasses = (next: Settings_Serialize["pob"]["classes"]) =>
    update((d) => ({ ...d, pob: { ...d.pob, classes: next } }));
  const hotkey = s.hotkeys.item_summary;
  const shown = [...sections, ...SUMMARY_SECTIONS.filter((x) => !sections.includes(x))];
  return (
    <div className={groups}>
      <p className="text-xs text-muted">
        {t("summary.help", { hotkey: isUnbound(hotkey) ? `"${t("hotkeys.item_summary")}"` : formatChord(hotkey) })}
      </p>
      <Group title={t("summary.sections")}>
        {shown.map((section) => {
          const i = sections.indexOf(section);
          const label = t(`hotkeys.${section}`);
          return (
            <div key={section} className="flex items-center pl-3" data-testid="summary-section">
              <IconButton
                label={t("summary.moveUp", { section: label })}
                disabled={i <= 0}
                onClick={() => swap(i, i - 1)}
                className="disabled:opacity-30"
              >
                <ArrowUpIcon />
              </IconButton>
              <IconButton
                label={t("summary.moveDown", { section: label })}
                disabled={i < 0 || i === sections.length - 1}
                onClick={() => swap(i, i + 1)}
                className="disabled:opacity-30"
              >
                <ArrowDownIcon />
              </IconButton>
              <div className="min-w-0 flex-1">
                <SwitchField
                  label={label}
                  description={
                    section === "compare_build" && !s.pob.enabled
                      ? t("summary.needsPob", { setting: t("pob.enable"), tab: t("settings.tabs.pob") })
                      : t(`summary.about.${section}`)
                  }
                  checked={i >= 0}
                  disabled={i >= 0 && sections.length === 1}
                  onChange={(on) => setSections(on ? [...sections, section] : sections.filter((x) => x !== section))}
                />
              </div>
            </div>
          );
        })}
      </Group>
      <Group title={t("results.listings")}>
        <SwitchField
          label={t("summary.compareListings")}
          description={t("summary.compareListingsHelp")}
          checked={s.summary.compare_listings}
          onChange={(compare_listings) => update((d) => ({ ...d, summary: { ...d.summary, compare_listings } }))}
        />
      </Group>
      {s.pob.enabled && sections.includes("compare_build") && (
        <Group title={t("pob.classes")}>
          <fieldset aria-label={t("pob.classes")} className="flex flex-col gap-3 px-4 py-3">
            {Object.entries(CLASS_GROUPS).map(([group, kinds]) => (
              <div key={group} className="flex flex-wrap gap-1.5">
                {kinds.map((c) => (
                  <ChipToggle
                    key={c}
                    label={t(`pob.class.${c}`)}
                    pressed={classes.includes(c)}
                    onChange={(on) => setClasses(COMPARABLE.filter((x) => (x === c ? on : classes.includes(x))))}
                  />
                ))}
              </div>
            ))}
          </fieldset>
        </Group>
      )}
    </div>
  );
}

function PobTab({ s, update, errors }: TabProps) {
  const { t } = useTranslation();
  const setPob = (patch: Partial<Settings_Serialize["pob"]>) => update((d) => ({ ...d, pob: { ...d.pob, ...patch } }));
  const { enabled, port, both_slots } = s.pob;
  const { data: builds } = usePobBuilds(port, enabled && !errors["pob.port"]);
  const error = builds?.status === "error" ? builds.error : null;
  const hotkey = s.hotkeys.compare_build;
  return (
    <div className={groups}>
      <Group>
        <SwitchField
          label={t("pob.enable")}
          description={t("pob.enableHelp", {
            hotkey: isUnbound(hotkey) ? `"${t("hotkeys.compare_build")}"` : formatChord(hotkey),
          })}
          checked={enabled}
          onChange={(on) => setPob({ enabled: on })}
        />
        {enabled && (
          <Row label={t("pob.port")} htmlFor="set-pob-port" description={t("pob.portHelp")} error={errors["pob.port"]}>
            <NumberInput
              id="set-pob-port"
              label={t("pob.port")}
              format={{ useGrouping: false }}
              value={port}
              min={1024}
              max={65535}
              invalid={Boolean(errors["pob.port"])}
              onChange={(v) => v !== null && setPob({ port: v })}
            />
          </Row>
        )}
        {enabled && error && (
          <p role="status" className="flex items-center gap-2 px-4 py-3 text-xs text-muted">
            <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-warn-dot" aria-hidden="true" />
            {error.kind === "pob_unavailable" ? t("pob.unavailable") : error.message}
          </p>
        )}
        {enabled && builds?.status === "ok" && <BuildRow port={port} builds={builds.data} />}
      </Group>
      {enabled && (
        <Group>
          <SwitchField
            label={t("pob.bothSlots")}
            description={t("pob.bothSlotsHelp")}
            checked={both_slots}
            onChange={(on) => setPob({ both_slots: on })}
          />
        </Group>
      )}
    </div>
  );
}

/** Opens the chosen build in PoB Redux at once: it is not a Divvy setting, so there is nothing to save. */
function BuildRow({ port, builds: { open, saved } }: { port: number; builds: Builds_Serialize }) {
  const { t } = useTranslation();
  const command = useCommand();
  const client = useQueryClient();
  const [opening, setOpening] = useState<string | null>(null);
  const [unsaved, setUnsaved] = useState<{ path: string; name: string; open: string } | null>(null);

  const choose = async (path: string, discard: boolean) => {
    setUnsaved(null);
    setOpening(path);
    const res = await command(commands.openPobBuild(port, path, discard));
    if (res.status === "ok" && !res.data) {
      setUnsaved({ path, name: saved.find((b) => b.path === path)?.name ?? "", open: open?.name ?? "" });
    }
    await client.invalidateQueries({ queryKey: keys.pobBuilds(port) });
    setOpening(null);
  };

  const options = saved.map((b) => ({
    value: b.path,
    label: b.class ? t("pob.buildOption", { name: b.name, class: b.class, level: b.level }) : b.name,
  }));
  const current = open?.path ?? "";
  if (!saved.some((b) => b.path === current)) {
    // The open build was never saved, is outside the builds folder, or there is none.
    options.unshift({
      value: current,
      label: open ? t("pob.buildLevel", { name: open.name, level: open.level }) : t("pob.noBuild"),
    });
  }
  return (
    <Row label={t("pob.build")} htmlFor="set-pob-build" description={t("pob.buildHelp")}>
      <SelectField<string>
        id="set-pob-build"
        label={t("pob.build")}
        hideLabel
        disabled={opening !== null}
        value={opening ?? current}
        options={options}
        onChange={(path) => path !== current && void choose(path, false)}
      />
      <AlertDialog.Root open={unsaved !== null} onOpenChange={(o) => !o && setUnsaved(null)}>
        <AlertDialog.Portal>
          <AlertDialog.Backdrop className="fixed inset-0 z-50 bg-black/60" />
          <AlertDialog.Popup className="fixed top-1/2 left-1/2 z-50 flex w-96 -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-xl border border-line bg-surface p-4 text-fg shadow-2xl">
            <AlertDialog.Title className="text-base font-semibold">
              {t("pob.unsavedTitle", { name: unsaved?.name })}
            </AlertDialog.Title>
            <AlertDialog.Description className="text-sm text-muted">
              {t("pob.unsavedText", { name: unsaved?.open })}
            </AlertDialog.Description>
            <div className="flex justify-end gap-2 pt-1">
              <Button onClick={() => setUnsaved(null)}>{t("pob.cancel")}</Button>
              <Button variant="primary" onClick={() => unsaved && void choose(unsaved.path, true)}>
                {t("pob.discard")}
              </Button>
            </div>
          </AlertDialog.Popup>
        </AlertDialog.Portal>
      </AlertDialog.Root>
    </Row>
  );
}

type BackendChoice = BackendKind | "auto";

function PlatformTab({ s, update }: TabProps) {
  const { t } = useTranslation();
  const choices: BackendChoice[] = ["auto", "windows", "macos", "x11", "wayland", "fake"];
  return (
    <Group>
      <Row label={t("settings.backend")} htmlFor="set-backend" description={t("settings.backendHelp")}>
        <SelectField<BackendChoice>
          id="set-backend"
          label={t("settings.backend")}
          hideLabel
          value={s.platform.backend_override ?? "auto"}
          options={choices.map((v) => ({ value: v, label: t(`backend.${v}`) }))}
          onChange={(v) =>
            update((d) => ({ ...d, platform: { ...d.platform, backend_override: v === "auto" ? null : v } }))
          }
        />
      </Row>
    </Group>
  );
}
