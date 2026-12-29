# Screenshots

Every view of Divvy, taken from the browser preview (`pnpm --dir web dev` outside the app, which fakes the backend with
the test fixtures). Text is in Geist and Geist Mono, which Divvy bundles, so they look the same on every system;
Thai and CJK text falls back to the system's own UI font.

Retake them all after a web change with `make screenshots` (it needs Chromium), or only some with
`make screenshots NAMES="price-check settings-price-check"`. `web/scripts/screenshots.mjs` lists them; it also makes the
README's `readme-*.png`, the same views framed in pairs of one height so its table cells match. Each view is shown
in Ember dark, the default, with every palette in dark and light under it.

## Item summary

<img src="images/item-summary.png" width="420" alt="The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/item-summary.png" alt="Ember dark: The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters"></td><td width="50%" valign="top"><img src="images/item-summary-ember-light.png" alt="Ember light: The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/item-summary-graphite-dark.png" alt="Graphite dark: The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters"></td><td width="50%" valign="top"><img src="images/item-summary-graphite-light.png" alt="Graphite light: The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/item-summary-abyss-dark.png" alt="Abyss dark: The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters"></td><td width="50%" valign="top"><img src="images/item-summary-abyss-light.png" alt="Abyss light: The item summary for a rare helmet: a sidegrade for the open build, with the stats it would change and the requirements it would leave unmet, then its prices, cheapest listings and editable trade filters"></td></tr>
</table>

</details>

## Price check

<img src="images/price-check.png" width="420" alt="The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/price-check.png" alt="Ember dark: The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters"></td><td width="50%" valign="top"><img src="images/price-check-ember-light.png" alt="Ember light: The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/price-check-graphite-dark.png" alt="Graphite dark: The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters"></td><td width="50%" valign="top"><img src="images/price-check-graphite-light.png" alt="Graphite light: The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/price-check-abyss-dark.png" alt="Abyss dark: The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters"></td><td width="50%" valign="top"><img src="images/price-check-abyss-light.png" alt="Abyss light: The price check panel for a rare helmet: the minimum, median and maximum prices and the cheapest listings, then its stats and properties as editable trade filters"></td></tr>
</table>

</details>

## Build comparison

<img src="images/compare-build.png" width="420" alt="The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/compare-build.png" alt="Ember dark: The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB"></td><td width="50%" valign="top"><img src="images/compare-build-ember-light.png" alt="Ember light: The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/compare-build-graphite-dark.png" alt="Graphite dark: The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB"></td><td width="50%" valign="top"><img src="images/compare-build-graphite-light.png" alt="Graphite light: The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/compare-build-abyss-dark.png" alt="Abyss dark: The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB"></td><td width="50%" valign="top"><img src="images/compare-build-abyss-light.png" alt="Abyss light: The build comparison for a rare helmet: a sidegrade for the open build, with the stats it would change, the requirements it would leave unmet, and a link to equip it in PoB"></td></tr>
</table>

</details>

## Settings

### General

<img src="images/settings-general.png" width="896" alt="The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-general.png" alt="Ember dark: The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks"></td><td width="50%" valign="top"><img src="images/settings-general-ember-light.png" alt="Ember light: The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-general-graphite-dark.png" alt="Graphite dark: The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks"></td><td width="50%" valign="top"><img src="images/settings-general-graphite-light.png" alt="Graphite light: The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-general-abyss-dark.png" alt="Abyss dark: The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks"></td><td width="50%" valign="top"><img src="images/settings-general-abyss-light.png" alt="Abyss light: The General tab: language, theme, colour palette, start at login, start minimised to tray and automatic update checks"></td></tr>
</table>

</details>

### Hotkeys

<img src="images/settings-hotkeys.png" width="896" alt="The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-hotkeys.png" alt="Ember dark: The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy"></td><td width="50%" valign="top"><img src="images/settings-hotkeys-ember-light.png" alt="Ember light: The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-hotkeys-graphite-dark.png" alt="Graphite dark: The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy"></td><td width="50%" valign="top"><img src="images/settings-hotkeys-graphite-light.png" alt="Graphite light: The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-hotkeys-abyss-dark.png" alt="Abyss dark: The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy"></td><td width="50%" valign="top"><img src="images/settings-hotkeys-abyss-light.png" alt="Abyss light: The Hotkeys tab: item summary Ctrl+D, price check Ctrl+P and compare with build Ctrl+B, each with its pinned key, the key to hold for a pinned panel, open settings Ctrl+Space, open on trade site, and advanced item copy"></td></tr>
</table>

</details>

### Item summary

<img src="images/settings-item-summary.png" width="896" alt="The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-item-summary.png" alt="Ember dark: The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build"></td><td width="50%" valign="top"><img src="images/settings-item-summary-ember-light.png" alt="Ember light: The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-item-summary-graphite-dark.png" alt="Graphite dark: The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build"></td><td width="50%" valign="top"><img src="images/settings-item-summary-graphite-light.png" alt="Graphite light: The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-item-summary-abyss-dark.png" alt="Abyss dark: The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build"></td><td width="50%" valign="top"><img src="images/settings-item-summary-abyss-light.png" alt="Abyss light: The Item summary tab: the build comparison and the price check, each switched on and in order from top to bottom, comparing listings with the checked item, and the item types to compare with the build"></td></tr>
</table>

</details>

### Price check

<img src="images/settings-price-check.png" width="896" alt="The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-price-check.png" alt="Ember dark: The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go"></td><td width="50%" valign="top"><img src="images/settings-price-check-ember-light.png" alt="Ember light: The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-price-check-graphite-dark.png" alt="Graphite dark: The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go"></td><td width="50%" valign="top"><img src="images/settings-price-check-graphite-light.png" alt="Graphite light: The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-price-check-abyss-dark.png" alt="Abyss dark: The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go"></td><td width="50%" valign="top"><img src="images/settings-price-check-abyss-light.png" alt="Abyss light: The Price check tab: price source, league detection, default sellers, a contact e-mail, stat range widening, listings to fetch, remembered stat choices, currency comparison, and where prices and listings go"></td></tr>
</table>

</details>

### Path of Building

<img src="images/settings-path-of-building.png" width="896" alt="The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-path-of-building.png" alt="Ember dark: The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full"></td><td width="50%" valign="top"><img src="images/settings-path-of-building-ember-light.png" alt="Ember light: The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-path-of-building-graphite-dark.png" alt="Graphite dark: The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full"></td><td width="50%" valign="top"><img src="images/settings-path-of-building-graphite-light.png" alt="Graphite light: The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-path-of-building-abyss-dark.png" alt="Abyss dark: The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full"></td><td width="50%" valign="top"><img src="images/settings-path-of-building-abyss-light.png" alt="Abyss light: The Path of Building tab: comparing items with PoB Redux switched on, its MCP server port, the build to compare with, and showing both slots in full"></td></tr>
</table>

</details>

### Waystones

<img src="images/settings-waystones.png" width="896" alt="The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-waystones.png" alt="Ember dark: The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore"></td><td width="50%" valign="top"><img src="images/settings-waystones-ember-light.png" alt="Ember light: The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-waystones-graphite-dark.png" alt="Graphite dark: The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore"></td><td width="50%" valign="top"><img src="images/settings-waystones-graphite-light.png" alt="Graphite light: The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-waystones-abyss-dark.png" alt="Abyss dark: The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore"></td><td width="50%" valign="top"><img src="images/settings-waystones-abyss-light.png" alt="Abyss light: The Waystones tab: waystone mods grouped into player penalties, monsters and area rewards, each flagged danger, warn, good or ignore"></td></tr>
</table>

</details>

### Overlay

<img src="images/settings-overlay.png" width="896" alt="The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-overlay.png" alt="Ember dark: The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links"></td><td width="50%" valign="top"><img src="images/settings-overlay-ember-light.png" alt="Ember light: The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-overlay-graphite-dark.png" alt="Graphite dark: The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links"></td><td width="50%" valign="top"><img src="images/settings-overlay-graphite-light.png" alt="Graphite light: The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-overlay-abyss-dark.png" alt="Abyss dark: The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links"></td><td width="50%" valign="top"><img src="images/settings-overlay-abyss-light.png" alt="Abyss light: The Overlay tab: position, panel size and width, opacity, backdrop, auto-hide delay, the notice when Divvy finds the game, and item links"></td></tr>
</table>

</details>

### In game

<img src="images/settings-in-game.png" width="896" alt="The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-in-game.png" alt="Ember dark: The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel"></td><td width="50%" valign="top"><img src="images/settings-in-game-ember-light.png" alt="Ember light: The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-in-game-graphite-dark.png" alt="Graphite dark: The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel"></td><td width="50%" valign="top"><img src="images/settings-in-game-graphite-light.png" alt="Graphite light: The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-in-game-abyss-dark.png" alt="Abyss dark: The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel"></td><td width="50%" valign="top"><img src="images/settings-in-game-abyss-light.png" alt="Abyss light: The In game tab: chat command hotkeys such as /hideout on F5, the game log file, stash searches and switching stash tabs with Ctrl and the mouse wheel"></td></tr>
</table>

</details>

### Platform

<img src="images/settings-platform.png" width="896" alt="The Platform tab: the platform backend, automatic by default">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-platform.png" alt="Ember dark: The Platform tab: the platform backend, automatic by default"></td><td width="50%" valign="top"><img src="images/settings-platform-ember-light.png" alt="Ember light: The Platform tab: the platform backend, automatic by default"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-platform-graphite-dark.png" alt="Graphite dark: The Platform tab: the platform backend, automatic by default"></td><td width="50%" valign="top"><img src="images/settings-platform-graphite-light.png" alt="Graphite light: The Platform tab: the platform backend, automatic by default"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/settings-platform-abyss-dark.png" alt="Abyss dark: The Platform tab: the platform backend, automatic by default"></td><td width="50%" valign="top"><img src="images/settings-platform-abyss-light.png" alt="Abyss light: The Platform tab: the platform backend, automatic by default"></td></tr>
</table>

</details>

## Update available

<img src="images/update.png" width="896" alt="The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/update.png" alt="Ember dark: The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart"></td><td width="50%" valign="top"><img src="images/update-ember-light.png" alt="Ember light: The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/update-graphite-dark.png" alt="Graphite dark: The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart"></td><td width="50%" valign="top"><img src="images/update-graphite-light.png" alt="Graphite light: The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/update-abyss-dark.png" alt="Abyss dark: The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart"></td><td width="50%" valign="top"><img src="images/update-abyss-light.png" alt="Abyss light: The update banner above the settings: Divvy 0.2.0 is available, with Later and Install and restart"></td></tr>
</table>

</details>

## Diagnostics

The preview's `?platform=` picks what Diagnostics and Setup describe: `linux` is an X11 desktop running through
XWayland, `windows` is Windows 10/11, and macOS is the default.

### Linux

<img src="images/diagnostics-linux.png" width="672" alt="Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-linux.png" alt="Ember dark: Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked"></td><td width="50%" valign="top"><img src="images/diagnostics-linux-ember-light.png" alt="Ember light: Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-linux-graphite-dark.png" alt="Graphite dark: Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked"></td><td width="50%" valign="top"><img src="images/diagnostics-linux-graphite-light.png" alt="Graphite light: Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-linux-abyss-dark.png" alt="Abyss dark: Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked"></td><td width="50%" valign="top"><img src="images/diagnostics-linux-abyss-light.png" alt="Abyss light: Diagnostics on Linux through XWayland: version, backend, game data, league, settings and log files, and every capability ticked"></td></tr>
</table>

</details>

### Windows

<img src="images/diagnostics-windows.png" width="672" alt="Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-windows.png" alt="Ember dark: Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen"></td><td width="50%" valign="top"><img src="images/diagnostics-windows-ember-light.png" alt="Ember light: Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-windows-graphite-dark.png" alt="Graphite dark: Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen"></td><td width="50%" valign="top"><img src="images/diagnostics-windows-graphite-light.png" alt="Graphite light: Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-windows-abyss-dark.png" alt="Abyss dark: Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen"></td><td width="50%" valign="top"><img src="images/diagnostics-windows-abyss-light.png" alt="Abyss light: Diagnostics on Windows: version, backend, game data, league, settings and log files under AppData, every capability ticked, and notes on administrator mode and exclusive fullscreen"></td></tr>
</table>

</details>

### macOS

<img src="images/diagnostics-macos.png" width="672" alt="Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-macos.png" alt="Ember dark: Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors"></td><td width="50%" valign="top"><img src="images/diagnostics-macos-ember-light.png" alt="Ember light: Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-macos-graphite-dark.png" alt="Graphite dark: Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors"></td><td width="50%" valign="top"><img src="images/diagnostics-macos-graphite-light.png" alt="Graphite light: Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/diagnostics-macos-abyss-dark.png" alt="Abyss dark: Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors"></td><td width="50%" valign="top"><img src="images/diagnostics-macos-abyss-light.png" alt="Abyss light: Diagnostics on macOS: version, backend, game data, league and settings file, each capability with a tick or cross, missing permissions and recent errors"></td></tr>
</table>

</details>

## Setup

### Linux

<img src="images/onboarding-linux.png" width="672" alt="The setup view on X11 and XWayland: no extra setup needed">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-linux.png" alt="Ember dark: The setup view on X11 and XWayland: no extra setup needed"></td><td width="50%" valign="top"><img src="images/onboarding-linux-ember-light.png" alt="Ember light: The setup view on X11 and XWayland: no extra setup needed"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-linux-graphite-dark.png" alt="Graphite dark: The setup view on X11 and XWayland: no extra setup needed"></td><td width="50%" valign="top"><img src="images/onboarding-linux-graphite-light.png" alt="Graphite light: The setup view on X11 and XWayland: no extra setup needed"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-linux-abyss-dark.png" alt="Abyss dark: The setup view on X11 and XWayland: no extra setup needed"></td><td width="50%" valign="top"><img src="images/onboarding-linux-abyss-light.png" alt="Abyss light: The setup view on X11 and XWayland: no extra setup needed"></td></tr>
</table>

</details>

### Windows

<img src="images/onboarding-windows.png" width="672" alt="The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-windows.png" alt="Ember dark: The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator"></td><td width="50%" valign="top"><img src="images/onboarding-windows-ember-light.png" alt="Ember light: The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-windows-graphite-dark.png" alt="Graphite dark: The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator"></td><td width="50%" valign="top"><img src="images/onboarding-windows-graphite-light.png" alt="Graphite light: The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-windows-abyss-dark.png" alt="Abyss dark: The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator"></td><td width="50%" valign="top"><img src="images/onboarding-windows-abyss-light.png" alt="Abyss light: The setup view on Windows: use windowed or borderless fullscreen, and run Divvy as administrator if the game runs as administrator"></td></tr>
</table>

</details>

### macOS

<img src="images/onboarding-macos.png" width="672" alt="The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-macos.png" alt="Ember dark: The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings"></td><td width="50%" valign="top"><img src="images/onboarding-macos-ember-light.png" alt="Ember light: The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-macos-graphite-dark.png" alt="Graphite dark: The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings"></td><td width="50%" valign="top"><img src="images/onboarding-macos-graphite-light.png" alt="Graphite light: The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/onboarding-macos-abyss-dark.png" alt="Abyss dark: The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings"></td><td width="50%" valign="top"><img src="images/onboarding-macos-abyss-light.png" alt="Abyss light: The setup view on macOS: Accessibility, Screen Recording and Input Monitoring, each granted or with a button to open System Settings"></td></tr>
</table>

</details>

## Ready notice

Shown briefly over the game when Divvy finds the game window.

<img src="images/ready-notice.png" width="300" alt="The ready notice: Divvy, ready and running in the background">

<details>
<summary>Every palette, dark and light</summary>

<table>
<tr><th>Dark</th><th>Light</th></tr>
<tr><th colspan="2">Ember</th></tr>
<tr><td width="50%" valign="top"><img src="images/ready-notice.png" alt="Ember dark: The ready notice: Divvy, ready and running in the background"></td><td width="50%" valign="top"><img src="images/ready-notice-ember-light.png" alt="Ember light: The ready notice: Divvy, ready and running in the background"></td></tr>
<tr><th colspan="2">Graphite</th></tr>
<tr><td width="50%" valign="top"><img src="images/ready-notice-graphite-dark.png" alt="Graphite dark: The ready notice: Divvy, ready and running in the background"></td><td width="50%" valign="top"><img src="images/ready-notice-graphite-light.png" alt="Graphite light: The ready notice: Divvy, ready and running in the background"></td></tr>
<tr><th colspan="2">Abyss</th></tr>
<tr><td width="50%" valign="top"><img src="images/ready-notice-abyss-dark.png" alt="Abyss dark: The ready notice: Divvy, ready and running in the background"></td><td width="50%" valign="top"><img src="images/ready-notice-abyss-light.png" alt="Abyss light: The ready notice: Divvy, ready and running in the background"></td></tr>
</table>

</details>
