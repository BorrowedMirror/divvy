package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/data"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

type fakeUpdater struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (u *fakeUpdater) InstallUpdate(context.Context) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	return u.err
}

// pricedApp is an app whose price sources talk to a [tradeMock], with the rare gloves copied.
func pricedApp(t *testing.T, settings func(s *config.Settings)) (*App, *tradeMock, core.FilterSet) {
	t.Helper()
	m := newTradeMock(t)
	st := newTestState(t)
	st.setPriceSources(m.sources(t))
	if settings != nil {
		s := st.Settings()
		settings(&s)
		st.setSettings(s)
	}
	a, _, _ := newTestAppOn(t, st, platformtest.Options{})
	item := corpusText(t, "gloves/rare-stocky-mitts")
	_, filters, err := a.handleItemText(item, true)
	require.NoError(t, err)
	return a, m, filters
}

func equivalents(s core.PriceSummary) []*core.Price {
	var out []*core.Price
	for _, l := range s.Listings {
		out = append(out, l.Equivalent)
	}
	return out
}

func TestInstallUpdateNeedsAnUpdater(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	s := NewService(a)
	err := s.InstallUpdate(t.Context())
	assert.Equal(t, ipc.KindUpdate, ipc.From(err).Kind)

	u := &fakeUpdater{}
	a.SetUpdater(u)
	require.NoError(t, s.InstallUpdate(t.Context()))
	u.err = errors.New("download failed")
	require.ErrorContains(t, s.InstallUpdate(t.Context()), "download failed")
	assert.Equal(t, 2, u.calls)
}

func TestListLeaguesRemembersThemForAutoDetection(t *testing.T) {
	m := newTradeMock(t)
	st := newTestState(t)
	st.setPriceSources(m.sources(t))
	a, _, _ := newTestAppOn(t, st, platformtest.Options{})
	leagues, err := NewService(a).ListLeagues(t.Context())
	require.NoError(t, err)
	require.Len(t, leagues, 2)
	assert.Equal(t, "Dawn", leagues[0].ID)
	assert.Equal(t, "Dawn", st.league())

	m.fail("leagues")
	st.setLeagues(nil)
	_, err = a.ListLeagues(t.Context())
	require.Error(t, err)
	assert.Equal(t, "Standard", st.league(), "a failed list is not remembered")
}

func TestCurrencyIconsComeFromTheTradeSite(t *testing.T) {
	m := newTradeMock(t)
	st := newTestState(t)
	st.setPriceSources(m.sources(t))
	a, _, _ := newTestAppOn(t, st, platformtest.Options{})
	icons, err := NewService(a).CurrencyIcons(t.Context())
	require.NoError(t, err)
	require.Len(t, icons, 1)
	assert.Equal(t, "divine", icons[0].ID)
	assert.Equal(t, "Divine Orb", icons[0].Name)
}

func TestQueryPricePricesTheLastItemWithRates(t *testing.T) {
	a, m, filters := pricedApp(t, nil)
	paths := config.Under(t.TempDir())
	a.st.paths = &paths
	summary, err := NewService(a).QueryPrice(t.Context(), filters)
	require.NoError(t, err)
	assert.Equal(t, core.SourceTrade, summary.Source)
	require.Len(t, summary.Listings, 2)
	assert.Equal(t, []*core.Price{nil, {Amount: 2, Currency: "divine"}}, equivalents(summary), "converted with poe2scout's rates")
	assert.Equal(t, 1, m.hit("scout-leagues"))
	require.NotNil(t, summary.TradeURL)
	u, ok := a.st.lastTradeURL()
	require.True(t, ok)
	assert.Equal(t, *summary.TradeURL, u)
	assert.FileExists(t, filepath.Join(paths.CacheDir, filterMemoryFile), "the filters are remembered")
}

func TestQueryPriceWithoutRatesKeepsTheTradeSummary(t *testing.T) {
	a, m, filters := pricedApp(t, nil)
	m.fail("scout-leagues")
	summary, err := a.queryPrice(t.Context(), filters)
	require.NoError(t, err)
	assert.Equal(t, []*core.Price{nil, nil}, equivalents(summary))

	a, m, filters = pricedApp(t, func(s *config.Settings) { s.Trade.ConvertPrices = false })
	_, err = a.queryPrice(t.Context(), filters)
	require.NoError(t, err)
	assert.Zero(t, m.hit("scout-leagues"), "no rates wanted")
}

func TestQueryPriceFailuresAreRecorded(t *testing.T) {
	a, m, filters := pricedApp(t, func(s *config.Settings) { s.Trade.RememberFilters = false })
	m.fail("search")
	_, err := a.queryPrice(t.Context(), filters)
	require.Error(t, err)
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "price query")
	assert.Nil(t, a.st.lastPriceSummary())
}

func TestWithRatesIfWantedOnlyConvertsTradeListings(t *testing.T) {
	src := &priceSources{}
	settings := config.DefaultSettings()
	aggregated := core.PriceSummary{Source: core.SourcePoeNinja, Listings: []core.Listing{{}}}
	got := withRatesIfWanted(t.Context(), src, &settings, "Standard", aggregated)
	assert.Equal(t, aggregated, got)
	empty := core.PriceSummary{Source: core.SourceTrade}
	got = withRatesIfWanted(t.Context(), src, &settings, "Standard", empty)
	assert.Equal(t, empty, got)
}

func TestPriceCheckWithTextParsesIt(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		s := NewService(a)
		text := corpusText(t, "gloves/rare-stocky-mitts")
		resp, err := s.PriceCheck(t.Context(), ipc.PriceCheckRequest{Text: &text})
		require.NoError(t, err)
		assert.Equal(t, "Stocky Mitts", resp.Item.BaseType)
		assert.True(t, d.overlay.IsVisible())

		bad := "Item Class: Nonsense\nRarity: Rare\n--------\nWhat"
		_, err = s.PriceCheck(t.Context(), ipc.PriceCheckRequest{Text: &bad})
		require.Error(t, err)
		_, err = a.priceCheck(t.Context(), ipc.PriceCheckRequest{})
		require.Error(t, err, "the game copies nothing")
	})
}

func TestCopyTextPutsTextOnTheClipboard(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{})
	s := NewService(a)
	require.NoError(t, s.CopyText("@Seller hi"))
	text, ok := h.Clipboard.Peek()
	assert.True(t, ok)
	assert.Equal(t, "@Seller hi", text)

	h.Clipboard.SetFailing(true)
	assert.Equal(t, ipc.KindPlatform, ipc.From(s.CopyText("x")).Kind)

	a.st.platform = nil
	assert.Equal(t, ipc.KindPlatform, ipc.From(s.CopyText("x")).Kind)
}

func TestOpenLookupOpensTheSiteForTheItem(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	s := NewService(a)
	require.NoError(t, s.OpenLookup(LookupWiki, "Stocky Mitts"))
	assert.Equal(t, []string{"https://www.poe2wiki.net/wiki/Stocky_Mitts"}, d.openedURLs())
	assert.Equal(t, ipc.KindInternal, ipc.From(s.OpenLookup(LookupPoe2db, "  ")).Kind)

	d.change(func(d *fakeDesktop) { d.openErr = errors.New("no browser") })
	err := s.OpenLookup(LookupPoe2db, "Stocky Mitts")
	assert.Equal(t, ipc.KindInternal, ipc.From(err).Kind)
	assert.Contains(t, err.Error(), "no browser")
}

func TestOpenTradeReportsBrowserFailures(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	d.change(func(d *fakeDesktop) { d.openErr = errors.New("no browser") })
	err := a.openTrade("https://www.pathofexile.com/trade2/search/poe2/Standard/abc")
	assert.Equal(t, ipc.KindInternal, ipc.From(err).Kind)
	assert.Error(t, a.openTrade("https://www.pathofexile.com/trade2/%zz"), "an unparsable URL")
}

func TestOverlaySnapshotIsNilBeforeAnyItem(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	assert.Nil(t, NewService(a).GetOverlaySnapshot())
}

func TestWaystoneModsListTheGameDataMods(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	mods, err := NewService(a).WaystoneMods(t.Context())
	require.NoError(t, err)

	st, err := NewState(StateOptions{Settings: config.DefaultSettings()})
	require.NoError(t, err)
	a.st = st
	extras := a.waystoneMods()
	assert.NotEmpty(t, extras, "the extra mods without game data")
	assert.Greater(t, len(mods), len(extras), "the game data adds its explicit mods")
}

func TestRebindHotkeyChangesOneHotkey(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, _ := newTestAppOn(t, st, platformtest.Options{})
		s := NewService(a)
		settings := a.st.Settings()
		settings.Chat.Commands = []config.ChatCommand{{Text: "/hideout"}}
		settings.Stash.Searches = []config.StashSearch{{Text: "ring"}}
		_, err := a.applySettings(settings)
		require.NoError(t, err)

		chord := func(k string) platform.Chord { return platform.NewChord(k, platform.Ctrl, platform.Shift) }
		keys := []struct {
			action platform.HotkeyAction
			key    string
			got    func(s *config.Settings) platform.Chord
		}{
			{platform.Action(platform.ItemSummary), "F8", func(s *config.Settings) platform.Chord { return s.Hotkeys.ItemSummary }},
			{platform.Action(platform.ItemSummaryPinned), "F9", func(s *config.Settings) platform.Chord { return *s.Hotkeys.ItemSummaryPinned }},
			{platform.Action(platform.PriceCheck), "F1", func(s *config.Settings) platform.Chord { return s.Hotkeys.PriceCheck }},
			{platform.Action(platform.PriceCheckPinned), "F2", func(s *config.Settings) platform.Chord { return *s.Hotkeys.PriceCheckPinned }},
			{platform.Action(platform.CompareBuild), "F7", func(s *config.Settings) platform.Chord { return s.Hotkeys.CompareBuild }},
			{platform.Action(platform.CompareBuildPinned), "F10", func(s *config.Settings) platform.Chord { return *s.Hotkeys.CompareBuildPinned }},
			{platform.Action(platform.OpenSettings), "F3", func(s *config.Settings) platform.Chord { return s.Hotkeys.OpenSettings }},
			{platform.Action(platform.OpenTrade), "F4", func(s *config.Settings) platform.Chord { return s.Hotkeys.OpenTrade }},
			{platform.ChatAction(0), "F5", func(s *config.Settings) platform.Chord { return s.Chat.Commands[0].Chord }},
			{platform.StashSearchAction(0), "F6", func(s *config.Settings) platform.Chord { return s.Stash.Searches[0].Chord }},
		}
		for _, k := range keys {
			require.NoError(t, s.RebindHotkey(t.Context(), k.action, chord(k.key)), k.key)
		}
		got := a.st.Settings()
		for _, k := range keys {
			assert.Equal(t, chord(k.key), k.got(&got), k.key)
		}

		err = s.RebindHotkey(t.Context(), platform.StashSearchAction(5), chord("F12"))
		assert.Equal(t, ipc.KindConfig, ipc.From(err).Kind)
	})
}

func TestRecheckPermissionsEmitsChanges(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	probe := &fakeProbe{}
	a.permissions = newPermissions(platform.BackendMacOS, platform.Capabilities{}, false, probe)
	s := NewService(a)
	assert.Same(t, a.permissions, a.Permissions())
	assert.False(t, s.GetPermissions().Blocked())
	s.RecheckPermissions()
	assert.Empty(t, d.named(ipc.EventPermissionsChanged))

	probe.setMissing(permAccessibility)
	report := s.RecheckPermissions()
	assert.True(t, report.Blocked())
	changed := d.named(ipc.EventPermissionsChanged)
	require.Len(t, changed, 1)
	assert.Equal(t, report, changed[0].(ipc.PermissionsChanged).Report)

	require.NoError(t, s.RequestPermission(permAccessibility))
	assert.Equal(t, []string{permAccessibility}, probe.opened)
	assert.Equal(t, ipc.KindPlatform, ipc.From(s.RequestPermission("camera")).Kind)
}

func TestDiagnosticsNameTheSettingsAndLogFiles(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	s := NewService(a)
	d := s.GetDiagnostics()
	assert.Nil(t, d.SettingsPath)
	assert.Nil(t, d.LogPath)
	assert.Equal(t, Version, d.Version)
	assert.Contains(t, d.Capabilities.Notes, "fake backend (platformtest)")

	paths := config.Under(t.TempDir())
	a.st.paths = &paths
	a.st.logPath = filepath.Join(paths.CacheDir, "divvy.log")
	d = s.GetDiagnostics()
	require.NotNil(t, d.SettingsPath)
	assert.Equal(t, paths.SettingsFile, *d.SettingsPath)
	require.NotNil(t, d.LogPath)
	assert.Equal(t, a.st.logPath, *d.LogPath)
}

func TestServiceForwardsTheSimpleCommands(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		s := NewService(a)
		assert.Equal(t, a.st.Settings(), s.GetSettings())

		require.NoError(t, s.OpenSettings())
		assert.True(t, d.settings.IsVisible())
		require.NoError(t, s.CloseSettings())
		assert.False(t, d.settings.IsVisible())

		_, _, err := a.handleItemText(item, false)
		require.NoError(t, err)
		assert.True(t, s.GetOverlayLayout().Cover, "unpinned over the game")
		require.NoError(t, s.SetOverlayPinned(true))
		assert.True(t, a.st.pinned.Load())
		assert.False(t, s.GetOverlayLayout().Cover, "pinned: just the card")
		require.NoError(t, s.ResizeOverlay(500, 300))
		_, _, w, h := d.overlay.Bounds()
		assert.Equal(t, [2]int32{500, 300}, [2]int32{w, h})
		require.NoError(t, s.CardKeyboard(true))
		assert.Equal(t, platform.KeyboardNone, d.keyboardMode(), "only Wayland-native")
		require.NoError(t, s.CardRegion(0, 0, 420, 300))
		assert.Equal(t, cardBox{width: 420, height: 300}, a.st.cardBox())
		require.NoError(t, s.ResizeCard(true))
		assert.True(t, a.st.resizingCard.Load())
		require.NoError(t, s.ResizeCard(false))
		assert.False(t, a.st.resizingCard.Load())
		require.NoError(t, s.DragCard(ipc.DragStart, 0, 0))
		assert.True(t, a.st.dragging())
		require.NoError(t, s.DragCard(ipc.DragEnd, 0, 0))
		require.NoError(t, s.HideOverlay())
		assert.False(t, d.overlay.IsVisible())

		require.NoError(t, s.ClearFilterMemory())
	})
}

func TestFindGameLogNamesAConfiguredFile(t *testing.T) {
	s := NewService(nil)
	assert.Nil(t, s.FindGameLog(filepath.Join(t.TempDir(), "missing.txt")))
	path := filepath.Join(t.TempDir(), "Client.txt")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	got := s.FindGameLog(path)
	require.NotNil(t, got)
	assert.Equal(t, path, *got)
}

func TestDataVersionPrefersTheGameVersion(t *testing.T) {
	gameData := func(version *string) func() (*data.GameData, error) {
		return func() (*data.GameData, error) {
			return &data.GameData{Manifest: data.Manifest{GeneratedAt: "2026-11-01T00:00:00Z", GameVersion: version}}, nil
		}
	}
	testCases := []struct {
		name     string
		version  *string
		expected string
	}{
		{"GameVersion", new("0.4.0"), "0.4.0"},
		{"Blank", new("  "), "2026-11-01T00:00:00Z"},
		{"Unknown", nil, "2026-11-01T00:00:00Z"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st, err := NewState(StateOptions{Settings: config.DefaultSettings(), GameData: gameData(tc.version)})
			require.NoError(t, err)
			require.NotNil(t, st.waitData())
			v := st.dataVersion()
			require.NotNil(t, v)
			assert.Equal(t, tc.expected, *v)
		})
	}
}

func TestRecordingTheSharedPinnedChordFollowsItAgain(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	pinned := platform.Action(platform.ItemSummaryPinned)
	require.NoError(t, a.rebindHotkey(pinned, platform.NewChord("F6")))
	require.NotNil(t, a.st.Settings().Hotkeys.ItemSummaryPinned)
	require.NoError(t, a.rebindHotkey(pinned, platform.NewChord("KeyD", platform.Ctrl, platform.Alt)))
	assert.Nil(t, a.st.Settings().Hotkeys.ItemSummaryPinned)
}
