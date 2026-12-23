package shell

import (
	"log/slog"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/BorrowedMirror/divvy/internal/app"
)

func TestMain(m *testing.M) {
	// No Wails loop runs in unit tests: UI-thread hops run inline, and a missing native
	// window is given up on quickly.
	invokeSync = func(f func()) { f() }
	nativePoll = time.Millisecond
	firstCheckDelay = time.Millisecond
	checkInterval = time.Millisecond
	os.Exit(m.Run())
}

// newTestShell builds a shell on the process-wide Wails application (application.New returns
// the first one on every later call), which is never run.
func newTestShell(t *testing.T) *Shell {
	t.Helper()
	s := New(Options{Assets: fstest.MapFS{}, Logger: slog.New(slog.DiscardHandler)})
	require.NotNil(t, s.App)
	return s
}

func newTestApp() *application.App {
	return New(Options{Assets: fstest.MapFS{}, Logger: slog.New(slog.DiscardHandler)}).App
}

var testLabels = app.TrayLabels{ItemSummary: "Item summary", Settings: "Settings", Diagnostics: "Diagnostics", Quit: "Quit", Tooltip: "Divvy"}

func TestNewCreatesHiddenWindows(t *testing.T) {
	s := newTestShell(t)

	assert.Equal(t, overlayWindow, s.Overlay.Name())
	assert.Equal(t, settingsWindow, s.Settings.Name())
	assert.Equal(t, noticeWindow, s.Notice.Name())
	for _, w := range []*application.WebviewWindow{s.Overlay, s.Settings, s.Notice} {
		assert.False(t, w.IsVisible(), w.Name())
	}
	assert.Equal(t, map[webview]string{s.Overlay: overlayTitle, s.Notice: noticeTitle}, s.toolTitles,
		"only the frameless helper windows get a tool-window title")
}

func TestNewWithSingleInstanceReusesTheApplication(t *testing.T) {
	first := newTestShell(t)
	s := New(Options{Assets: fstest.MapFS{}, SingleInstance: true, OnSecondInstance: func([]string) {}})
	assert.Same(t, first.App, s.App)
}

func TestTrayMenu(t *testing.T) {
	s := newTestShell(t)
	s.BuildTray(Icons{}, testLabels, TrayActions{})
	require.NotNil(t, s.Tray)

	menu := s.trayMenu(app.TrayLabels{ItemSummary: "Résumé", Settings: "Réglages", Diagnostics: "Diagnostic", Quit: "Quitter"})
	var labels []string
	for i := range 5 {
		item := menu.ItemAt(i)
		require.NotNil(t, item, i)
		if item.IsSeparator() {
			labels = append(labels, "---")
			continue
		}
		labels = append(labels, item.Label())
	}
	assert.Equal(t, []string{"Résumé", "Réglages", "Diagnostic", "---", "Quitter"}, labels)
	assert.Nil(t, menu.ItemAt(5))
}

func TestClosingTheSettingsWindowIsCancelled(t *testing.T) {
	s := newTestShell(t)
	reached := false
	s.Settings.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) { reached = true })
	s.Settings.HandleWindowEvent(uint(events.Common.WindowClosing))
	assert.False(t, reached, "a cancelled close runs no later hook, so Wails keeps the window")
}

func TestSetTrayLabelsWithoutATrayIsANoOp(t *testing.T) {
	s := &Shell{}
	assert.NotPanics(t, func() { s.SetTrayLabels(testLabels) })
	assert.Nil(t, s.Tray)
}

func TestCallSkipsNil(t *testing.T) {
	assert.NotPanics(t, func() { call(nil) })
	called := false
	call(func() { called = true })
	assert.True(t, called)
}
