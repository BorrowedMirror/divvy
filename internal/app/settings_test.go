package app

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

// breakNinjaURL makes building poe.ninja's client fail for the rest of the test.
func breakNinjaURL(t *testing.T) {
	t.Helper()
	old := ninjaBaseURL
	ninjaBaseURL = url.URL{Scheme: "ftp", Host: "poe.ninja"}
	t.Cleanup(func() { ninjaBaseURL = old })
}

// aFile is a regular file, for paths that need a directory there.
func aFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	return path
}

func TestApplySettingsRejectsInvalidSettings(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	next := a.st.Settings()
	next.Overlay.Scale = 9
	_, err := a.applySettings(next)
	assert.Equal(t, ipc.KindConfig, ipc.From(err).Kind)
	assert.Empty(t, d.named(ipc.EventSettingsChanged))
}

func TestApplySettingsRecordsAFailedRollback(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		before := a.st.Settings()
		require.NoError(t, a.RegisterSettingsHotkeys())
		next := before.Clone()
		next.Hotkeys.PriceCheck = platform.NewChord("KeyK", platform.Ctrl)
		h.Hotkeys.Block(next.Hotkeys.PriceCheck)
		h.Hotkeys.Block(before.Hotkeys.PriceCheck)
		_, err := a.applySettings(next)
		require.Error(t, err)
		errs := a.st.recentErrors()
		require.Len(t, errs, 2)
		assert.Contains(t, errs[0], "hotkey rollback failed")
		assert.Contains(t, errs[1], "register hotkeys")
	})
}

func TestApplySettingsRollsBackWhenThePriceSourcesFail(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	breakNinjaURL(t)
	next := a.st.Settings()
	next.Trade.Contact = new("me@example.com")
	_, err := a.applySettings(next)
	assert.Equal(t, ipc.KindConfig, ipc.From(err).Kind)
	assert.Nil(t, a.st.Settings().Trade.Contact)
	assert.Empty(t, d.named(ipc.EventSettingsChanged))
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "price sources")
}

func TestApplySettingsRollsBackWhenTheyCannotBeSaved(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	paths := config.Under(aFile(t))
	a.st.paths = &paths
	next := a.st.Settings()
	next.UI.Language = "de"
	_, err := a.applySettings(next)
	require.Error(t, err)
	assert.Equal(t, "en", a.st.Settings().UI.Language)
	assert.Empty(t, d.named(ipc.EventSettingsChanged))
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "save settings")
}

func TestApplySettingsTogglesStartAtLogin(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the XDG autostart entry is Linux-only")
	}
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	a, _, _ := newTestApp(t, platformtest.Options{})
	next := a.st.Settings()
	require.False(t, next.UI.Autostart)
	next.UI.Autostart = true
	_, err := a.applySettings(next)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(cfg, "autostart", "divvy.desktop"))

	t.Setenv("XDG_CONFIG_HOME", aFile(t))
	next.UI.Autostart = false
	_, err = a.applySettings(next)
	assert.Equal(t, ipc.KindPlatform, ipc.From(err).Kind)
	assert.True(t, a.st.Settings().UI.Autostart, "rolled back")
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "start at login")
}

func TestSettingsOverTheGameRecordARaiseFailure(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		d.change(func(d *fakeDesktop) { d.raiseErr = errors.New("BadMatch") })
		a.ShowSettings("settings")
		assert.True(t, d.settings.IsVisible())
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "settings raise")
	})
}
