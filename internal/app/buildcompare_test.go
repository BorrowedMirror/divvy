package app

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

func fakePobRedux(t *testing.T, handler http.HandlerFunc) uint16 {
	t.Helper()
	// os.UserConfigDir reads one of these, depending on the OS.
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(key, dir)
	}
	configDir, err := os.UserConfigDir()
	require.NoError(t, err)
	token := filepath.Join(configDir, "dev.pobredux.desktop", "mcp-token")
	require.NoError(t, os.MkdirAll(filepath.Dir(token), 0o700))
	require.NoError(t, os.WriteFile(token, []byte("secret"), 0o600))
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	n, err := strconv.ParseUint(port, 10, 16)
	require.NoError(t, err)
	return uint16(n)
}

func enablePob(a *App, port uint16) {
	a.st.settingsMu.Lock()
	defer a.st.settingsMu.Unlock()
	a.st.settings.Pob.Enabled = true
	a.st.settings.Pob.Port = port
}

func TestCompareBuildNeedsTheSettingAndAnItem(t *testing.T) {
	port := fakePobRedux(t, func(http.ResponseWriter, *http.Request) { t.Error("nothing may be sent") })
	a, _, _ := newTestApp(t, platformtest.Options{})
	s := NewService(a)
	_, err := s.CompareBuild(t.Context())
	assert.Equal(t, ipc.KindConfig, ipc.From(err).Kind)
	assert.Equal(t, ipc.KindConfig, ipc.From(s.EquipInPob(t.Context(), "Gloves")).Kind)

	enablePob(a, port)
	_, err = s.CompareBuild(t.Context())
	assert.Equal(t, ipc.KindNoItem, ipc.From(err).Kind)
}

func TestCompareBuildReportsHowPobReduxAnswered(t *testing.T) {
	status, body := http.StatusOK, `{"result":{"isError":true,"content":[{"text":"no build is open"}]}}`
	port := fakePobRedux(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	a, _, _ := newTestApp(t, platformtest.Options{})
	s := NewService(a)
	enablePob(a, port)
	_, _, err := a.handleItemText(corpusText(t, "gloves/rare-stocky-mitts"), false)
	require.NoError(t, err)

	_, err = s.CompareBuild(t.Context())
	assert.Equal(t, ipc.KindPob, ipc.From(err).Kind)
	assert.Equal(t, ipc.KindPob, ipc.From(s.EquipInPob(t.Context(), "Gloves")).Kind)
	assert.Empty(t, a.st.recentErrors())

	_, err = s.OpenPobBuild(t.Context(), port, "/b/a.xml", true)
	assert.Equal(t, ipc.KindPob, ipc.From(err).Kind)

	body = `{"result":{"structuredContent":{"name":"Nightahfall","level":65,"game":"poe2","builds":[]}}}`
	builds, err := s.PobBuilds(t.Context(), port)
	require.NoError(t, err)
	assert.Equal(t, "Nightahfall", builds.Open.Name)
	opened, err := s.OpenPobBuild(t.Context(), port, "/b/a.xml", false)
	require.NoError(t, err)
	assert.True(t, opened)

	status = http.StatusInternalServerError
	_, err = s.CompareBuild(t.Context())
	assert.Equal(t, ipc.KindInternal, ipc.From(err).Kind)
	assert.Len(t, a.st.recentErrors(), 1)
}

func TestCompareBuildWithoutPobRedux(t *testing.T) {
	port := fakePobRedux(t, nil)
	configDir, err := os.UserConfigDir()
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(filepath.Join(configDir, "dev.pobredux.desktop")))
	_, err = NewService(nil).PobBuilds(t.Context(), port)
	assert.Equal(t, ipc.KindPobUnavailable, ipc.From(err).Kind)
}

func TestCompareHotkeyFollowsPobRedux(t *testing.T) {
	port := fakePobRedux(t, nil)
	configDir, err := os.UserConfigDir()
	require.NoError(t, err)
	a, _, h := newTestApp(t, platformtest.Options{})
	require.NoError(t, a.RegisterSettingsHotkeys())
	bound := func() bool {
		_, ok := h.Hotkeys.Registered()[platform.Action(platform.CompareBuild)]
		_, pinned := h.Hotkeys.Registered()[platform.Action(platform.CompareBuildPinned)]
		assert.Equal(t, ok, pinned)
		return ok
	}
	a.checkPob()
	assert.False(t, bound(), "comparing is off")
	enablePob(a, port)
	a.checkPob()
	assert.True(t, bound())
	require.NoError(t, os.RemoveAll(filepath.Join(configDir, "dev.pobredux.desktop")))
	a.checkPob()
	assert.False(t, bound(), "PoB Redux is gone")
}

func TestATakenCompareHotkeyIsReported(t *testing.T) {
	port := fakePobRedux(t, nil)
	a, _, h := newTestApp(t, platformtest.Options{Window: game()})
	enablePob(a, port)
	h.Hotkeys.Block(platform.NewChord("KeyB", platform.Ctrl))
	a.checkPob()
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "Ctrl+B")
	assert.Contains(t, h.Hotkeys.Registered(), platform.Action(platform.ItemSummary))
}

func TestPobWatcherKeepsChecking(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{})
		detected := func() {
			enablePob(a, config.DefaultSettings().Pob.Port)
			a.st.pobDetected.Store(true)
			require.NoError(t, a.RegisterSettingsHotkeys())
			// Off again, so that the watcher drops the hotkey without looking for a server.
			a.st.settingsMu.Lock()
			a.st.settings.Pob.Enabled = false
			a.st.settingsMu.Unlock()
			require.Contains(t, h.Hotkeys.Registered(), platform.Action(platform.CompareBuild))
		}
		detected()
		a.RunPobWatcher()
		synctest.Wait()
		assert.NotContains(t, h.Hotkeys.Registered(), platform.Action(platform.CompareBuild))
		detected()
		time.Sleep(pobPoll)
		synctest.Wait()
		assert.NotContains(t, h.Hotkeys.Registered(), platform.Action(platform.CompareBuild))
	})
}

func TestPobWithoutAConfigDirectory(t *testing.T) {
	for _, key := range []string{"XDG_CONFIG_HOME", "HOME", "AppData"} {
		t.Setenv(key, "")
	}
	s := NewService(nil)
	_, err := s.PobBuilds(t.Context(), 7315)
	require.Error(t, err)
	_, err = s.OpenPobBuild(t.Context(), 7315, "/b/a.xml", false)
	require.Error(t, err)
	assert.False(t, pobDetected(t.Context(), 7315))
}

func TestHotkeysChooseWhatIsShownForTheItem(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	prices, build := config.SectionPriceCheck, config.SectionCompareBuild
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		press := func(kind platform.HotkeyKind) *ipc.ItemCopied {
			a.PressHotkey(platform.Action(kind))
			synctest.Wait()
			require.True(t, d.overlay.IsVisible())
			shown := a.overlaySnapshot()
			a.PressHotkey(platform.Action(kind))
			require.False(t, d.overlay.IsVisible())
			// Past the pause between two copies.
			time.Sleep(time.Second)
			return shown
		}
		assert.Equal(t, []config.SummarySection{prices}, press(platform.ItemSummary).Sections, "comparing is off")
		enablePob(a, 1)
		assert.Equal(t, []config.SummarySection{build, prices}, press(platform.ItemSummary).Sections)
		assert.Equal(t, []config.SummarySection{prices}, press(platform.PriceCheck).Sections)
		assert.Equal(t, []config.SummarySection{build}, press(platform.CompareBuild).Sections)
		assert.False(t, press(platform.CompareBuild).Pinned)
		assert.True(t, press(platform.CompareBuildPinned).Pinned)
		assert.True(t, press(platform.ItemSummaryPinned).Pinned)
	})
}

func TestSummarySections(t *testing.T) {
	prices, build := config.SectionPriceCheck, config.SectionCompareBuild
	s := config.DefaultSettings()
	s.Pob.Enabled = true
	s.Summary.Sections = []config.SummarySection{prices, build}
	assert.Equal(t, []config.SummarySection{prices, build}, summarySections(&s, core.ClassRing))
	assert.Equal(t, []config.SummarySection{prices}, summarySections(&s, core.ClassWaystone))
	s.Summary.Sections = []config.SummarySection{build}
	assert.Equal(t, []config.SummarySection{build}, summarySections(&s, core.ClassRing))
	assert.Equal(t, []config.SummarySection{prices}, summarySections(&s, core.ClassWaystone), "nothing else to show")
}
