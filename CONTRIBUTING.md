# Contributing to Divvy

Thanks for helping! Divvy is a Path of Exile 2 price-check overlay: a Go app built on [Wails v3](https://v3.wails.io)
(`cmd/divvy`, `internal/*`) and a React 19 + Vite web UI (`web/`) that the binary embeds. See
[docs/architecture.md](docs/architecture.md) for how the pieces fit together.

By participating you agree to the [Code of Conduct](CODE_OF_CONDUCT.md). Security issues go through
[SECURITY.md](SECURITY.md), not public issues.

## Development setup

All platforms need:

- **Go**, the version in `go.mod`. A newer local Go downloads the pinned `toolchain` on its own.
- **Node.js 26** and **pnpm** (version pinned by `packageManager` in `web/package.json`; `corepack enable` picks it up).
- For the pre-commit hook: **shellcheck**, **trufflehog** and **zizmor**. The hook checks for them first and stops with
  a list of what is missing. Cargo is only needed to change `tools/game-extract`.

The other tools (the Wails CLI with its built-in Task runner, govulncheck, go-licenses, kjanat's actionlint for the
GitHub workflows and editorconfig-checker) are pinned in `tools/go.mod` and run through `go tool -modfile=tools/go.mod`.
golangci-lint is pinned on its own in `tools/golangci-lint/go.mod`, because its dependencies conflict with the Wails
CLI's. There is nothing else to install. CI runs every linter the hook does, plus osv-scanner,
in the **Repository checks** job.

### Linux (Debian/Ubuntu)

```sh
sudo apt-get install -y libwebkit2gtk-4.1-dev libgtk-3-dev libgtk-layer-shell-dev \
  libxkbcommon-dev pkg-config
# headless display tests (optional locally, used in CI)
sudo apt-get install -y xvfb openbox xdotool
```

Fedora: `webkit2gtk4.1-devel gtk3-devel gtk-layer-shell-devel libxkbcommon-devel`. Arch:
`webkit2gtk-4.1 gtk3 gtk-layer-shell libxkbcommon xdotool`.

Linux builds use the `gtk3` build tag (GTK 3 and WebKitGTK 4.1); the `Taskfile.yml` tasks add it for you. Without it the
build targets GTK 4.

### macOS

Install the Xcode command line tools (`xcode-select --install`). Running the overlay needs the Accessibility permission,
and preferably Screen Recording, for your terminal or the built app (System Settings -> Privacy & Security); see the
[README](README.md#macos-12) and [docs/research/macos.md](docs/research/macos.md). Dev builds that are re-signed on
every build can lose these grants.

### Windows

Go, Node.js and pnpm are enough to build and run: the Windows build needs no cgo, and WebView2 ships with Windows 10/11.
`go test -race` (used by `make test` and `make coverage`) needs cgo, so install a gcc toolchain such as MinGW-w64 for
it.

### First run

```sh
pnpm --dir web install                 # web deps, commitlint, lefthook
pnpm --dir web exec lefthook install   # hooks from .lefthook.yml: a tools check, then actionlint, biome --write, editorconfig-checker, golangci-lint --fix, rustfmt (if Cargo is installed), shellcheck, sort-package-json, trufflehog, tsc and zizmor on commit; commitlint on commit-msg
pnpm --dir web build                   # the binary embeds web/dist, so build it first
go run -tags gtk3 ./cmd/divvy            # Linux; drop -tags gtk3 on Windows and macOS
```

## Everyday commands

Everyday work is plain Go: `go build`, `go test ./...`, `go vet ./...`, and `go generate ./...` to regenerate
`web/src/bindings.ts` (after changing the IPC service) and the commit docs (after changing `.commit-config.toml`). On
Linux add `-tags gtk3`. The rest are [Task](https://taskfile.dev) tasks in `Taskfile.yml`, run with the Task runner
built into the Wails CLI (pinned in `tools/go.mod`, so nothing needs installing). The `Makefile` passes every target
through to it, and `NAME=value` arguments to the task:

```sh
make                 # lists the tasks
make check           # = the pinned wails3 CLI, built without cgo, running `task check`
```

Without `make` (a plain Windows shell), run `go tool -modfile=tools/go.mod wails3 task <task>` (on Linux, prefix
`CGO_ENABLED=0`: a cgo build of the CLI needs GTK4 headers). It runs one task per invocation.

| Task | What it does |
| --- | --- |
| `make dev` | `wails3 dev`: Vite with hot reload in the app's windows, and a Go rebuild and restart on every Go change (`build/config.yml`) |
| `make run` | builds the frontend and a development binary (`target/go/divvy`) and runs it |
| `make test` | `go test -race ./...` |
| `make fmt` | formats the Go code with golangci-lint's formatters (gofumpt and goimports) |
| `make check` | go vet for the host, `GOOS=windows` and `GOOS=darwin` (`-tags purego`, since cgo needs the macOS SDK); `go test -race`; `bindgen -check`; `commitconfig -check`; golangci-lint for the same three targets (`.golangci.yml`, which also checks formatting and runs gosec); actionlint over the workflows; editorconfig-checker (`.editorconfig`) over every tracked file; shellcheck over the shell scripts |
| `make vuln` | govulncheck for the same three targets |
| `make licenses:check` | fails when a dependency's licence is outside the policy in `cmd/release/notices.go` |
| `make coverage` | `go test -race` with one coverage profile per internal package in `target/go/coverage/` (one per Codecov flag), plus `internal/app` with `-tags testhook` and the `cmd/` tests (outside Codecov) on Linux |
| `make coverage:x11` / `coverage:wayland` | the x11test (private Xvfb servers; needs Xvfb, openbox, xdotool, xclip) and waylandtest (headless sway; grim for the wailsproto check, vkcube and a GPU that can present for the Vulkan layer's tests) suites with coverage, into the same directory; run after `make coverage`, which clears it |
| `make coverage:check` | fails if a package's Linux coverage is below its floor; run after `make coverage coverage:x11 coverage:wayland` |
| `make coverage:native` | on Windows and macOS, the native backend's wintest or mactest suite with coverage: it opens the fake game, takes the focus and injects keys on the current desktop (macOS needs the Accessibility permission for the terminal); run after `make coverage` |
| `make layer` / `layer:test` | builds the Vulkan layer (`layer/`, see [layer/README.md](layer/README.md)) into `target/layer` and `layer/dist`, which Divvy embeds; `layer:test` also runs its C unit tests. It needs a C compiler and the wayland-client headers, and downloads the pinned Vulkan headers on first use |
| `make coverage:e2e` | the e2e suite of this OS (X11 on Linux) against a `-cover` build of the test-hook app, converted with `go tool covdata` to `target/go/coverage/e2e-<x11\|macos\|windows>.out` |
| `make generate` | `go generate ./...` |
| `make package:windows` | cross-compiles `divvy.exe` (no cgo) with its icon, manifest and version info, then builds the per-user NSIS installer `target/go/divvy-<version>-windows-x64-setup.exe` and the update exe |
| `make package:linux` | builds `target/go/divvy-<version>-linux-x86_64.AppImage` with `wails3 generate appimage` (downloads linuxdeploy on first use), and `divvy-<version>-linux-x86_64.tar.gz` of the binary |
| `make package:macos` | universal `Divvy.app`, `target/go/divvy-<version>-macos-universal.dmg` and the update zip; macOS only |
| `make screenshots` | retakes every screenshot in [docs/screenshots.md](docs/screenshots.md) from the browser preview after a web change (needs Chromium; `NAMES="price-check settings-price-check"` for only some) |
| `make notices` | writes `target/go/THIRD-PARTY-NOTICES.html` |
| `make release patch` | commits `release: vX.Y.Z` on a new `release/vX.Y.Z` branch with the next version (`patch`, `minor`, `major`, or `BUMP=X.Y.Z[-PRE]`) stamped into `VERSION` and `web/package.json` (see [releasing](docs/contributing/releasing.md)) |
| `make updater:keygen` | prints a new updater key pair (see [releasing](docs/contributing/releasing.md#updates)) |
| `make data:refresh` | `go run ./cmd/datarefresh refresh`: downloads the trade2 data and RePoE exports (cached in `target/data-cache`; `OFFLINE=1` reuses the cache) and rebuilds the bundled game data in `internal/data/assets` |
| `make fixtures:record` | `go run ./cmd/datarefresh fixtures`: re-records the trade fixtures in `internal/trade/testdata/fixtures` from the live API, 2 s between requests (`LEAGUE=`, `BASE_TYPE=`) |
| `pnpm --dir web test` / `coverage` / `lint` / `typecheck` | Vitest, biome, tsc |

Coverage targets (Codecov status checks, `.codecov.yml`): core, trade >= 99% lines; app, ipc >= 98%; bindgen >= 97%;
data, shell, gamelog, pob >= 96%; enum, web >= 95%; config >= 94%; platform >= 93%; autostart >= 90%; patch coverage >= 80%.
CI itself also fails below the per-package floors of `make coverage:check` (Linux) and the Vitest thresholds (`web/vite.config.ts`).
Linux CI adds the test-hook, x11test and waylandtest runs to the unit profiles, and Windows and
macOS CI the wintest and mactest runs; the e2e runs are reported under their own `e2e` flag.

Development builds (`go build`, `make run`, `make dev`) are Wails dev builds: the web inspector is available and
`FRONTEND_DEVSERVER_URL` is honoured. Packages are built with the `production` tag. Packaging steps the `go` command
can't do (installers, signing updates, notices) live in `cmd/release` (`go run ./cmd/release -h`). The version comes
from the `VERSION` file (`-version` or `DIVVY_RELEASE_VERSION` overrides it for a package:
`DIVVY_RELEASE_VERSION=0.2.0 task package:linux`); a plain `go build` reports `dev`.

Over a network mount (NFS, SMB), edits made on another machine raise no file change events, so `make dev` neither hot
reloads nor rebuilds. `DIVVY_DEV_POLL=1 make dev` makes Vite poll the web sources instead; Go changes still need a
restart.

### Packages

The Windows installer is cross-compiled, so it builds on Linux too. It installs for the current user to
`%LOCALAPPDATA%\Divvy` and uses the same registry keys as the installer of earlier releases, so it upgrades such an
install in place. It needs `makensis` (Debian/Ubuntu: `nsis`; Arch: `nsis` from the AUR). Distribution packages ship
either the 64-bit or the 32-bit NSIS stubs; either works. When the system NSIS has neither, the task adds the 32-bit
ones from the official NSIS zip (pinned SHA-256) under `target/go/nsis/`.

The AppImage needs `file` and `readelf` (binutils). The macOS package needs a Mac. Nothing is code-signed yet; the macOS
bundle is signed ad hoc only.

### Game translations

The translations for non-English game clients come from the game's own files. The **Data refresh** workflow keeps them
current; this is how to rebuild them by hand. The files are Oodle-compressed, which only the small Rust tool in
`tools/game-extract` reads. It is the one Rust program left in the repository and needs only a Rust toolchain:

```sh
go run ./cmd/datarefresh client   # downloads about 170 MB the first time, then only changed files
go run ./cmd/datarefresh l10n target/data-cache/client/l10n-raw.json
```

To read an installed copy of the game instead:

```sh
cargo run --release --manifest-path tools/game-extract/Cargo.toml -- l10n <game dir> target/l10n-raw.json
go run ./cmd/datarefresh l10n target/l10n-raw.json
```

`<game dir>` is the folder holding `Bundles2/`. Run it after `make data:refresh`, which keeps the translations it finds.
`game-extract file <game dir> <path> <out>` copies a single game file out (`list:<text>` as the path lists the matching
paths instead).

### End-to-end tests

The e2e tests run the real app against `e2e/cmd/fake-game` (a window titled "Path of Exile 2" that puts an item on the
clipboard when it gets the copy chord; X11, native Wayland, Windows and macOS) and a mock trade2 API. They are Go tests
in `e2e/` behind the `e2e` build tag. They start a test-hook build of the app (`-tags testhook`) with a fresh
`DIVVY_CONFIG_DIR`, point its trade, poe2scout and poe.ninja URLs at the mock, and drive it over the test hook on
127.0.0.1. The hook's `dom <window> <selector>` command checks what the overlay and settings pages render, without
WebDriver.

The scripts build the web UI, the test-hook app (`target/go/divvy-e2e`) and the fake game (`target/e2e/fake-game`), set
up the session, then run `go test -tags e2e ./e2e/...`. `e2e/scripts/fake-game-smoke-{x11,wayland}.sh` check the fake
game on its own (copy chords, clipboard, `--log-keys`).

```sh
make e2e:x11            # Linux: Xvfb + openbox, real Ctrl+D presses (xdotool)
make e2e:wayland        # Linux: headless sway + virtual keyboard (E2E_XWAYLAND=1 for XWayland)
make e2e:stacking       # Linux: overlay stacking over a fullscreen game (needs the binaries above)
make e2e:macos          # macOS desktop (bash e2e/scripts/run-macos.sh)
make e2e:windows        # Windows desktop (pwsh e2e/scripts/run-windows.ps1)
```

`RUN=<regexp>` picks tests (`make e2e:x11 RUN=TestPriceCheck`). `SKIP_BUILD=1` (`-SkipBuild` for the PowerShell script)
reuses the binaries. Each script lists the tools it needs in its header comment. The `DIVVY_E2E_*` variables (binary
paths, how the price check is triggered, where logs are kept) are listed in `e2e/doc.go`. Each step of a test ends with
a screenshot of the whole screen (also when it fails), kept in `$DIVVY_E2E_ARTIFACTS/screenshots/`, so set
`DIVVY_E2E_ARTIFACTS=target/e2e/logs` to look at them; CI uploads them as `e2e-screenshots-<job>`, and all of them
on one page, `e2e-screenshots.html`, linked from the run's summary. With a display already running,
`go test -tags e2e ./e2e/...` works on its own, and `-run TestMockTrade` needs no display.

The Wayland-native backend also has its own end-to-end test against a private headless sway (needs `sway`; it skips
without): `go test -tags 'waylandtest gtk3' ./internal/platform/wayland/`. It covers the virtual keyboard, the signal
triggers, the layer-shell overlay (covering its output, the input region), the game window's focus and, with `vkcube`
and the layer built (`make layer`), the Vulkan layer in a Wayland and an XWayland game.

## Commits and pull requests

We use conventional commits, enforced by commitlint on every commit and on the PR title. The allowed types and scopes
are listed in [docs/contributing/commit-message.md](docs/contributing/commit-message.md) (generated from
`.commit-config.toml`; edit that file and run `go generate ./...` to change them).

- Header: `<type>(<scope>): <summary>`, at most 72 characters, imperative, lowercase, no period.
- Body: explain **why**, not what.
- Keep commits small and atomic; one logical change each.

Before opening a PR, run `make check` and, for web changes, `pnpm --dir web lint` (Biome and the order of
`package.json`; `pnpm --dir web format` fixes both), `pnpm --dir web typecheck` and `pnpm --dir web coverage`. If you
change the IPC service or its types, run `go generate ./...` and commit `web/src/bindings.ts`.

Divvy is an AI-assisted project, and AI-assisted contributions are welcome on the same terms as any other: you must
understand every line you submit and be able to explain it in review, and you're responsible for it as its author.
[How Divvy is built](#how-divvy-is-built) describes how the project itself uses AI.

### Reporting a wrong price

Use the "Price check is wrong" issue form and paste the copied item text (Ctrl+Alt+C in game). A fix should add that
text to `internal/core/testdata/corpus/` so it stays fixed.

## How Divvy is built

Divvy is an AI-assisted project. Its maintainer designs it, sets its architecture and conventions, and understands and
owns every line of it; AI coding agents (Claude Code) speed up writing the code, tests and documentation. Every change
is reviewed and committed by the maintainer, who signs off and GPG-signs every commit, and is held to the same standard
as a contribution: understood well enough to explain in review.

Every change goes through the same checks in CI: linting, race-enabled tests with coverage targets, and end-to-end tests
against a fake game under X11, headless sway, Windows and macOS. Releases are built in CI with [SLSA Build Level
3](https://slsa.dev/spec/v1.0/levels#build-l3) provenance, so a download can be traced back to the commit it was built
from ([docs/contributing/releasing.md](docs/contributing/releasing.md#provenance)). The maintainer is responsible for
what ships, bugs included.

## Releases (maintainers)

Run `make release patch` (or `minor`, `major`), push the `release/v<version>` branch it makes, and squash-merge its
`release: v<version>` pull request. Merging tags the release (`tag-release.yml`), and the tag runs `release.yml`, which
produces a draft GitHub release whose notes GitHub generates from the merged pull requests, grouped by the labels
`pr-labels.yml` applies from each title, with the highlights first. See
[docs/contributing/releasing.md](docs/contributing/releasing.md).
