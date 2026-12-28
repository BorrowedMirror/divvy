# Divvy contracts

The interfaces between the parts of Divvy that are not obvious from a single package: the package boundaries, the IPC
between the Go backend and the web UI, the command line, the test hook, the settings and data files, and the generated
files. The Go API of each package is documented in its own doc comments (`go doc ./internal/<package>`); this page does
not repeat it.

Changing a contract: prefer the smallest compatible change (a new optional field, a new command), and update this page
in the same pull request.

## Data flow

```text
hotkey (platform.HotkeyHost), tray, `divvy --trigger` or SIGUSR2/SIGUSR1
  -> app.Flow copy flow (platform.CopyItemText) -> core.ParseItem
  -> core.StatMatcher (data.GameData as core.Catalog) -> core.BuildFilters
  -> event `item-copied` -> web overlay
web edits the FilterSet -> command `query_price` -> trade.PriceSource -> PriceSummary
web compares the item (when `sections` includes `compare_build`) -> command `compare_build` -> pob.Client -> PoB Redux on this machine
```

## Packages and boundaries

| Package | Role | May import (internal) |
| --- | --- | --- |
| `internal/core` | Pure domain logic: item model, parser, stat matcher, query builder, price summaries. No I/O. | nothing |
| `internal/data` | Bundled game data (`internal/data/assets`, go:embed), decoded once; implements `core.Catalog`. | `core` |
| `internal/trade` | trade2 client, poe.ninja and poe2scout behind `trade.PriceSource`; header-driven rate limiter; response cache. | `core` |
| `internal/pob` | Client for the MCP server of a PoB Redux running on this machine: scores an item against the open build, equips it. | `core` |
| `internal/platform` | OS integration interfaces (`WindowTracker`, `HotkeyHost`, `InputListener`, `InputSimulator`, `Clipboard`, `OverlayWindow` and its optional extras such as `Fullscreener` and `OutputCoverer`), `Capabilities`, backend detection and the copy flow. | nothing |
| `internal/platform/{x11,wayland,win,mac}` | One backend each. | `platform` |
| `internal/config` | `settings.toml` schema, migrations, validation, per-OS paths. | `core`, `platform`, `pob` |
| `internal/ipc` | Wire contract with the web UI: the command error `ipc.Error` (`IpcError` in TypeScript) and its kinds, request and result types (`PriceCheckRequest`, `Diagnostics`, `PermissionReport`), event names and payloads. | `config`, `core`, `platform`, `pob`, `trade` |
| `internal/app` | App behaviour: the price-check flow, state, the bound IPC service (`service.go`), test hook, logging, tray labels, permissions. Does not import Wails. | everything above, `web` |
| `internal/shell` | Wails wiring: windows, tray, single instance, hotkeys and clipboard adapters (unless the backend brings its own: `Parts.HotkeyHost`, `Parts.Clipboard`), updater. | `app`, `ipc`, `platform`, `product` |
| `internal/platform/platformtest` | In-memory fakes for every platform interface. Tests only. | `platform` |
| `internal/core/coretest` | The item-text corpus. Tests only. | nothing |
| `web` (Go package) | Embeds `web/dist` and the translation files. | nothing |
| `cmd/divvy` | `main`: picks the backend, builds the shell, wires the flow. | all of the above |

Rules that keep this testable:

- **core is pure.** Anything that touches the network, filesystem or OS lives elsewhere, so the parser and query logic
  can be tested exhaustively.
- **Platform behind interfaces.** The app sees only `platform.Platform`; tests use `platformtest` fakes. One global
  passive input hook per process, and hook callbacks only push into a channel. Missing permissions turn capabilities
  off; they never panic or spin.
- **Wails stays in the shell.** `app` and everything below it build and test without a window.
- **Compatible files.** The settings TOML and the JSON sent to the web UI keep the field names and value shapes of the
  earlier releases, so existing settings load unchanged. `internal/ipc` owns the JSON boundary: lists and maps are never
  `null` on the wire.

## IPC

The bound service is `app.Service` (`internal/app/service.go`): one method per command. The web UI calls the commands
and listens to the events only through the generated `web/src/bindings.ts` (commands are `snake_case`, e.g.
`get_settings`, `price_check`, `query_price`, `open_trade`); Biome forbids calling the Wails runtime's `Call` directly.

Events (`internal/ipc/events.go`): `item-copied`, `price-ready`, `price-failed`, `settings-changed`, `overlay-state`,
`overlay-layout`, `permissions-changed`, `update-available`.

`overlay-layout` (`{cover, clear, x, y}`) says how the overlay window is laid out. With `cover` the window covers the
game window (Wayland-native, where its position is unknown: the whole output it is on) with a dimmed backdrop, and the card is
drawn at `x, y` (CSS px) inside it; `clear` (Wayland-native, pinned) drops the backdrop, and only the card takes
input. While covering, the web view reports the card's box with `card_region`, which sets that input region and is
where a drag starts. `drag_card(phase, x, y)` sends a header drag's phase with the pointer's position in the window;
the backend reads the real cursor instead where it can. `resize_card(active)` brackets a resize by the card's corner
grip: meanwhile a card-sized window keeps its position and grows only into the monitor space right of and below it.
The web view sizes the card from `overlay.width` and `overlay.max_height` (or the grip's live size) and reports the
capped height with `resize_overlay`.

A `PriceSummary` listing carries its `item` when it comes from a trade site search (null for exchange listings, and when
the trade site describes the item in a shape Divvy does not know). `summary.compare_listings` says whether the card shown
for it compares its mods with the copied item's stats.

Every command that can fail returns `IpcError { kind, message, retry_after_ms }` (`ipc.Error`; the kinds are the
`ipc.Kind` constants): `parse`, `trade`, `rate_limited` (with `retry_after_ms`), `config`, `platform`, `no_item`,
`busy`, `update`, `pob` (PoB Redux refused the request), `pob_unavailable` (PoB Redux or its MCP server is not running),
`internal`.

`item-copied` lists in `sections` what the web view shows for the item, from top to bottom: `price_check`,
`compare_build` or both. It queries prices only when `price_check` is among them. The price check and compare hotkeys
send their own section; the item summary hotkeys send `summary.sections`, without `compare_build` while `pob.enabled` is
off or for an item class not in `pob.classes`, and `price_check` when nothing is left. The compare hotkeys are registered
only while `pob.enabled` is set and PoB Redux's MCP server is detected.

Each `hotkeys.*_pinned` is null while it follows its hotkey with `hotkeys.pinned_modifier` (`alt`, `shift` or `off`) added;
otherwise it is a chord of its own, or an empty one for none. `rebind_hotkey` stores null when given the chord it
would follow to.

`compare_build` and `equip_in_pob(slot)` use the last copied item and do nothing until `pob.enabled` is set. The first
leaves the build alone; the second changes the build open in PoB Redux, which the user saves there. `pob_builds(port)`
lists the saved builds and names the open one. `open_pob_build(port, path, discard)` opens a saved build in PoB Redux; it
returns false and changes nothing when the open build has unsaved changes and `discard` is not set.

`open_trade` opens only `https://` pathofexile.com URLs (or, in test-hook builds, the `DIVVY_TRADE_BASE_URL` host). Item
lookups open fixed sites only (`app.LookupURL`).

Windows: `overlay` (`/#/overlay`; transparent, undecorated, always on top, hidden by default) and `settings`
(`/#/settings`; also `#/diagnostics` and `#/onboarding`). The web UI picks its view from the hash (`web/src/route.ts`).
Wayland-native (with layer-shell, so not on GNOME), both are layer-shell surfaces on the overlay layer that cover their
output while shown.

## Command line, single instance and signals

`divvy [--trigger [--pinned] | --settings]`. One instance per user on every OS. A second launch opens the settings
window; with `--trigger` (`--pinned`) or `--settings` it presses the item summary (pinned item summary) or open settings
hotkey in the running instance, so pressing it again closes what it opened, and exits 0, or exits 1 with "no running
instance". On Unix the app also handles `SIGUSR2` (item summary) and `SIGUSR1` (pinned), so
`pkill -USR2 divvy` works. Triggers from every source are serialised; a trigger during a running copy is
dropped with an `IpcError` of kind `busy`. Test-hook runs (`DIVVY_TEST_HOOK` set) skip the single-instance check.

## Vulkan layer

On Linux, Divvy's Vulkan layer (`layer/`) speaks to Divvy over the abstract Unix socket `@divvy-layer-<uid>`, one line
of text per message; the lines are listed in [layer/README.md](layer/README.md#talking-to-divvy). Divvy keeps the mode
the game last ran in, as the layer reported it, in `<cache>/game-backend` (`wayland <pid>` or `x11 <pid>`). When it
restarts itself to follow the game, it waits for the bus to free its single-instance name first.

## Test hook

Compiled only into builds with `-tags testhook` (the e2e builds) and active only when `DIVVY_TEST_HOOK=<port>` is set.
It binds `127.0.0.1:<port>` (port 0 picks a free one; when `DIVVY_TEST_HOOK_PORT_FILE` names a file, the bound port is
written to it) and speaks a line protocol: one command per line, exactly one reply line each (`ok`, `err <message>`, or
JSON). When `DIVVY_TEST_HOOK_TOKEN` is set, the first line of every connection must be `auth <token>`; a line that
starts with an HTTP method closes the connection.

| Command | Effect / reply |
| --- | --- |
| `trigger 0\|1` | run the price-check flow (unpinned / pinned) |
| `text <json string>` | handle that item text directly, as if copied |
| `state` | JSON `{overlay_visible, overlay_pinned, settings_visible, tray_present, last_item, last_price, overlay_layout, ...}` |
| `settings` | current settings as JSON |
| `save_settings <json>` | validate and persist, like the `save_settings` command |
| `tray open_settings\|open_diagnostics\|price_check\|quit` | run that tray item (`err` without a tray) |
| `dom <overlay\|settings> <css selector>` | JSON `{exists, visible, text}` for the first match; read-only |
| `hide` | hide the overlay |
| `quit` | exit the app |

Test-hook builds also honour `DIVVY_TRADE_BASE_URL`, `DIVVY_NINJA_BASE_URL` and `DIVVY_SCOUT_BASE_URL`. Release builds
contain none of this.

## Fake game

`e2e/cmd/fake-game` opens a window titled `Path of Exile 2` (X11, native Wayland, Windows, macOS). On Ctrl+C (or Cmd+C)
it puts the normal item text on the clipboard, on Ctrl+Alt+C the advanced one. Flags: `--item <file>` /
`--corpus-id <id>`, `--advanced-item <file>` / `--advanced-corpus-id <id>`, `--corpus-dir` (env `DIVVY_CORPUS_DIR`),
`--exit-after <secs>`, `--size WxH` (default `1280x720`), `--log-keys`. Stdout: `READY` once the window is mapped,
`COPIED <n>` per copy, `EXIT` on shutdown, and with `--log-keys` `KEY <chord>` / `PASTE <text>`. `FAKE_GAME_DEBUG=1`
logs window events to stderr.

## Data files

| Files | Format | Written by |
| --- | --- | --- |
| `internal/data/assets/manifest.json` + `{stats,bases,uniques,statics,l10n}.json.zst` | zstd JSON; the manifest records schema version, sources and the sha256 of each decompressed file | `go run ./cmd/datarefresh refresh` and `l10n` |
| `internal/core/testdata/corpus/index.toml` + `<class>/<slug>.txt` | item texts as the game copies them | by hand (wrong-price reports) |
| `internal/trade/testdata/fixtures/` | recorded trade2, poe.ninja and poe2scout responses | `go run ./cmd/datarefresh fixtures` (trade2) |
| `settings.toml` | versioned TOML, migrated on load; unknown newer versions are refused | the app |

`core.Catalog` lookup semantics (stat kinds, generated aliases, the sanctum fallback, magic-name matching) are
documented on the interface and on `data.GameData`.

## Generated files

| File | Source | Regenerate | CI check |
| --- | --- | --- | --- |
| `web/src/bindings.ts` | `app.Service` and the `ipc` types | `go generate ./...` | `go run ./cmd/bindgen -check` |
| `.commitlintrc.json`, `docs/contributing/commit-message.md` | `.commit-config.toml` | `go generate ./...` | `go run ./cmd/commitconfig -check` |

## Environment variables

User-facing and development variables are listed in the [README](README.md#environment-variables); the e2e ones in
`e2e/doc.go`.
