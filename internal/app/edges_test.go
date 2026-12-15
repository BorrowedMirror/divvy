package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/data"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

const waitFor, tick = 5 * time.Second, 5 * time.Millisecond

func TestNewStateFailsWithoutPriceSources(t *testing.T) {
	breakNinjaURL(t)
	_, err := NewState(StateOptions{Settings: config.DefaultSettings()})
	require.Error(t, err)
}

func TestStateWithoutAPlatformHasNoCapabilities(t *testing.T) {
	st := newTestState(t)
	assert.Equal(t, platform.Capabilities{}, st.Capabilities())
	assert.Empty(t, st.capabilitiesWithNotes().Notes)
}

func TestDecodeDataRunsInTheBackground(t *testing.T) {
	st := newTestState(t)
	st.DecodeData()
	require.Eventually(t, func() bool { return st.data() != nil }, waitFor, tick)
	assert.Empty(t, st.recentErrors())

	failing, err := NewState(StateOptions{Settings: config.DefaultSettings(), GameData: func() (*data.GameData, error) {
		return nil, errors.New("corrupt bundle")
	}})
	require.NoError(t, err)
	failing.DecodeData()
	require.Eventually(t, func() bool { return failing.decoded.Load() }, waitFor, tick)
	assert.Nil(t, failing.data())
	errs := failing.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "corrupt bundle")
}

func TestStateWithoutASettingsDirectorySavesNothing(t *testing.T) {
	st := newTestState(t)
	st.rememberFilters(testFilters("accessory.ring", statChoice{"s1", false}))
	f := testFilters("accessory.ring", statChoice{"s1", true})
	st.applyFilterMemory(f)
	assert.Equal(t, []bool{true}, enabledStats(f), "nothing was remembered")
	require.NoError(t, st.clearFilterMemory())
	st.setDroppedPosition(point{1, 2})
	p, ok := st.droppedPosition()
	assert.True(t, ok, "kept for this run")
	assert.Equal(t, point{1, 2}, p)
	assert.Empty(t, st.recentErrors())
}

func TestStateRecordsCacheFilesItCannotWrite(t *testing.T) {
	paths := config.Under(t.TempDir())
	paths.CacheDir = aFile(t)
	st, err := NewState(StateOptions{Paths: &paths, Settings: config.DefaultSettings()})
	require.NoError(t, err)
	st.rememberFilters(testFilters("accessory.ring", statChoice{"s1", false}))
	st.setDroppedPosition(point{1, 2})
	errs := st.recentErrors()
	require.Len(t, errs, 2)
	assert.Contains(t, errs[0], "save remembered filters")
	assert.Contains(t, errs[1], "save panel position")
	f := testFilters("accessory.ring", statChoice{"s1", true})
	st.applyFilterMemory(f)
	assert.Equal(t, []bool{false}, enabledStats(f), "still remembered for this run")
}

func TestClearFilterMemoryReportsAFileItCannotRemove(t *testing.T) {
	paths := config.Under(t.TempDir())
	st, err := NewState(StateOptions{Paths: &paths, Settings: config.DefaultSettings()})
	require.NoError(t, err)
	dir := filepath.Join(paths.CacheDir, filterMemoryFile)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "child"), 0o700))
	err = st.clearFilterMemory()
	assert.Equal(t, ipc.KindConfig, ipc.From(err).Kind)
}

func TestWriteFileAtomicFailures(t *testing.T) {
	err := writeFileAtomic(filepath.Join(aFile(t), "x.json"), []byte("{}"))
	require.Error(t, err, "the directory is a file")

	dir := t.TempDir()
	target := filepath.Join(dir, "x.json")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "child"), 0o700))
	require.Error(t, writeFileAtomic(target, []byte("{}")), "a directory is in the way")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "the temporary file is removed")

	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		return // root, and Windows, write into read-only directories
	}
	ro := t.TempDir()
	require.NoError(t, os.Chmod(ro, 0o500))
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	require.Error(t, writeFileAtomic(filepath.Join(ro, "x.json"), []byte("{}")), "a read-only directory")
}

func TestLogFileAttachFailuresAndReattach(t *testing.T) {
	var file LogFile
	_, err := file.Attach(filepath.Join(aFile(t), "logs"))
	require.Error(t, err, "the directory is a file")
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, logFileName), 0o700))
	_, err = file.Attach(dir)
	require.Error(t, err, "a directory is in the way")
	require.NoError(t, file.Close(), "closing a file never attached")

	first, err := file.Attach(t.TempDir())
	require.NoError(t, err)
	second, err := file.Attach(t.TempDir())
	require.NoError(t, err)
	_, err = file.Write([]byte("to the second\n"))
	require.NoError(t, err)
	require.NoError(t, file.Close())
	b, err := os.ReadFile(first)
	require.NoError(t, err)
	assert.Empty(t, b)
	b, err = os.ReadFile(second)
	require.NoError(t, err)
	assert.Equal(t, "to the second\n", string(b))
}

func TestPriceSourceFailures(t *testing.T) {
	s := config.DefaultSettings()
	base, err := newPriceSources(&s)
	require.NoError(t, err)

	bad := s.Clone()
	bad.Trade.POESESSID = new("a\nb")
	_, err = newPriceSources(&bad)
	require.Error(t, err, "an invalid cookie")
	_, err = base.updated(&bad)
	require.Error(t, err, "an invalid cookie")

	breakNinjaURL(t)
	_, err = newPriceSources(&s)
	require.Error(t, err)
	ua := s.Clone()
	ua.Trade.Contact = new("me@example.com")
	_, err = base.updated(&ua)
	require.Error(t, err)
}

func TestPriceSourceForScoutFailsAfterNinja(t *testing.T) {
	old := scoutBaseURL
	scoutBaseURL.Scheme = "ftp"
	t.Cleanup(func() { scoutBaseURL = old })
	s := config.DefaultSettings()
	_, err := newPriceSources(&s)
	require.Error(t, err)
}

func TestPickPrefersTheChosenSourceWhenItSupportsTheItem(t *testing.T) {
	s := config.DefaultSettings()
	src, err := newPriceSources(&s)
	require.NoError(t, err)
	currency := &core.ParsedItem{Category: core.CategoryCurrency}
	rare := &core.ParsedItem{Category: core.CategoryEquipment}
	testCases := []struct {
		name     string
		kind     core.PriceSourceKind
		item     *core.ParsedItem
		expected any
	}{
		{"Trade", core.SourceTrade, currency, src.trade},
		{"Ninja", core.SourcePoeNinja, currency, src.ninja},
		{"Scout", core.SourcePoe2Scout, currency, src.scout},
		{"NinjaFallsBack", core.SourcePoeNinja, rare, src.trade},
		{"ScoutFallsBack", core.SourcePoe2Scout, rare, src.trade},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Same(t, tc.expected, src.pick(tc.kind, tc.item))
		})
	}
}

func TestRunPriceCheckWithoutAPlatform(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	a.st.platform = nil
	_, _, err := a.runPriceCheck(t.Context(), false)
	assert.Equal(t, ipc.KindPlatform, ipc.From(err).Kind)
}

func TestRunPriceCheckRecordsBackendFailures(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		h.InputSimulator.SetFailing(true)
		_, _, err := a.runPriceCheck(t.Context(), false)
		require.Error(t, err)
		assert.False(t, isSilentFailure(err))
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "copy item")
		assert.False(t, d.overlay.IsVisible())
	})
}

func TestRunPriceCheckStopsWhenCancelledDuringTheCopy(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, _, err := a.runPriceCheck(ctx, false)
		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, d.overlay.IsVisible())
	})
}

func TestGoSafeRecordsPanics(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, _ := newTestAppOn(t, st, platformtest.Options{})
		assert.Same(t, st, a.State())
		a.goSafe("boom", func() { panic("kaput") })
		synctest.Wait()
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Equal(t, "boom panicked: kaput", errs[0])
	})
}

func TestMustShowSettingsOnlyWithoutAnyWayIn(t *testing.T) {
	assert.True(t, MustShowSettings(false, false))
	assert.False(t, MustShowSettings(true, false))
	assert.False(t, MustShowSettings(false, true))
	assert.False(t, MustShowSettings(true, true))
}

func TestForeignItemTextIsTranslatedFirst(t *testing.T) {
	gameData, err := data.Bundled()
	require.NoError(t, err)
	var german *core.Language
	for i, l := range gameData.Bundle().Languages {
		if l.Code == "de" {
			german = &gameData.Bundle().Languages[i]
		}
	}
	require.NotNil(t, german)
	get := func(pairs [][2]string, en string) string {
		for _, p := range pairs {
			if p[0] == en {
				return p[1]
			}
		}
		t.Fatalf("no German %q", en)
		return ""
	}
	text := strings.Join([]string{
		get(german.Keys, "Item Class") + ": " + get(german.Classes, "Rings"),
		get(german.Keys, "Rarity") + ": " + get(german.Rarities, "Rare"),
		"Gale Loop",
		get(german.Bases, "Sapphire Ring"),
		"--------",
		get(german.Keys, "Item Level") + ": 75",
	}, "\n")

	a, _, _ := newTestApp(t, platformtest.Options{})
	item, _, err := a.handleItemText(text, true)
	require.NoError(t, err)
	assert.Equal(t, "Sapphire Ring", item.BaseType)
	assert.Contains(t, a.st.lastItemText(), "Item Class: Rings", "kept in English")
}

func TestSmallHelpers(t *testing.T) {
	assert.False(t, pasteStep("a").equal(press("Enter")))
	assert.Equal(t, len(waystoneModGroups), WaystoneModGroup("nope").rank())
	assert.Equal(t, ipc.KindPlatform, (&permissionRequestError{permission: "camera"}).IPCKind())
	assert.Equal(t, ipc.KindBusy, errBusy.IPCKind())
	staticProbe{"x"}.OpenSettings("x")
	assert.Equal(t, []string{"x"}, staticProbe{"x"}.Missing(), "opening settings changes nothing")
}

func TestFilterMemoryIgnoresItemsWithoutACategory(t *testing.T) {
	var m filterMemory
	f := testFilters("", statChoice{"s1", false})
	assert.False(t, m.record(f))
	m.record(testFilters("accessory.ring", statChoice{"s1", false}))
	uncategorised := testFilters("", statChoice{"s1", true})
	m.apply(uncategorised)
	assert.Equal(t, []bool{true}, enabledStats(uncategorised))
	other := testFilters("accessory.amulet", statChoice{"s1", true})
	m.apply(other)
	assert.Equal(t, []bool{true}, enabledStats(other), "another category")

	path := filepath.Join(t.TempDir(), filterMemoryFile)
	require.NoError(t, os.WriteFile(path, []byte(`{"categories":{"accessory.ring":null}}`), 0o600))
	assert.Equal(t, filterMemory{}, loadFilterMemory(path))
}

func TestTrayLocaleThatCannotBeReadMeansEnglish(t *testing.T) {
	locales := fstest.MapFS{"en/translation.json": {Data: []byte(`{"tray":{"quit":"Quit"}}`)}}
	assert.Equal(t, "Quit", trayLabelsFrom(locales, "de").Quit)
}

func TestNoticeRecordsWindowFailures(t *testing.T) {
	testCases := []struct {
		name    string
		backend platform.BackendKind
		fail    func(d *fakeDesktop)
	}{
		{"Raise", platform.BackendX11, func(d *fakeDesktop) { d.raiseErr = errors.New("BadMatch") }},
		{"Anchor", platform.BackendWayland, func(d *fakeDesktop) { d.anchorErr = errors.New("no layer shell") }},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = tc.backend
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
				d.change(tc.fail)
				a.gameFound(platform.Rect{Width: 1920, Height: 1080})
				assert.True(t, d.notice.IsVisible(), "shown anyway")
				errs := a.st.recentErrors()
				require.Len(t, errs, 1)
				assert.Contains(t, errs[0], "ready notice")
				a.dismissNotice()
			})
		})
	}
}

type gameNotRunning struct{ *platformtest.HotkeyHost }

func (gameNotRunning) LiveCapabilities(caps platform.Capabilities) platform.Capabilities {
	caps.GlobalHotkeys, caps.PassiveHook = false, false
	return caps
}

func TestDiagnosticsShowWhatWorksOnlyWhileTheGameRunsAsMissing(t *testing.T) {
	st := newTestState(t)
	p, h := platformtest.New(platformtest.Options{})
	st.platform = &p
	assert.True(t, st.capabilitiesWithNotes().GlobalHotkeys)

	p.Hotkeys = gameNotRunning{h.Hotkeys}
	assert.False(t, st.capabilitiesWithNotes().GlobalHotkeys)
	assert.True(t, st.Capabilities().GlobalHotkeys, "hotkeys are still registered")
}
