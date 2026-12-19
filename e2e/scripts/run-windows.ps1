# e2e on Windows: builds the web UI, the test-hook app and the fake game, then runs
# `go test -tags e2e ./e2e/...` on the current desktop.
#   pwsh e2e/scripts/run-windows.ps1 [-SkipBuild] [go test args...]      e.g. -run TestPriceCheck
# The price check is a real key press of the global hotkey (DIVVY_E2E_TRIGGER=native); the app's
# SendInput Ctrl+C then has to reach the focused fake game window. Knobs: the DIVVY_E2E_* variables in e2e/doc.go.
# Needs: go, pnpm.
param(
  [switch]$SkipBuild,
  [Parameter(ValueFromRemainingArguments = $true)][string[]]$GoTestArgs
)
$ErrorActionPreference = "Stop"
$repo = Resolve-Path (Join-Path $PSScriptRoot "..\..")

Push-Location $repo
try {
  if (-not $SkipBuild) {
    pnpm --dir web install --frozen-lockfile; if ($LASTEXITCODE) { throw "pnpm install failed" }
    pnpm --dir web build; if ($LASTEXITCODE) { throw "web build failed" }
    if (-not $env:DIVVY_E2E_APP) {
      go build -tags testhook -o target/go/divvy-e2e.exe ./cmd/divvy; if ($LASTEXITCODE) { throw "app build failed" }
    }
    if (-not $env:DIVVY_E2E_FAKE_GAME) {
      go build -o target/e2e/fake-game.exe ./e2e/cmd/fake-game; if ($LASTEXITCODE) { throw "fake-game build failed" }
    }
  }
  $env:DIVVY_BACKEND = "windows"
  if (-not $env:DIVVY_E2E_TRIGGER) { $env:DIVVY_E2E_TRIGGER = "native" }
  go test -tags e2e -count=1 -v ./e2e/... @GoTestArgs
  exit $LASTEXITCODE
} finally {
  Pop-Location
}
