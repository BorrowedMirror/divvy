package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestGameModeRoundTripsAndToleratesBadFiles(t *testing.T) {
	paths := config.Under(t.TempDir())
	assert.Equal(t, gameMode{}, loadGameMode(&paths))
	assert.Equal(t, gameMode{}, loadGameMode(nil))
	require.NoError(t, saveGameMode(&paths, gameMode{kind: platform.BackendWayland, pid: 42}))
	assert.Equal(t, gameMode{kind: platform.BackendWayland, pid: 42}, loadGameMode(&paths))
	for _, bad := range []string{"wayland", "windows 42", "x11 abc", ""} {
		require.NoError(t, os.WriteFile(filepath.Join(paths.CacheDir, gameModeFile), []byte(bad), 0o600))
		assert.Equal(t, gameMode{}, loadGameMode(&paths), bad)
	}
}

func TestFollowGame(t *testing.T) {
	both := platform.EnvProbe{OS: "linux", Display: ":0", WaylandDisplay: "wayland-1", Desktop: "labwc:wlroots"}
	gnome := platform.EnvProbe{OS: "linux", Display: ":0", WaylandDisplay: "wayland-0", Desktop: "GNOME"}
	wl := func(pid int) *gameMode { return &gameMode{kind: platform.BackendWayland, pid: pid} }
	x := func(pid int) *gameMode { return &gameMode{kind: platform.BackendX11, pid: pid} }
	testCases := []struct {
		name            string
		current         platform.BackendKind
		auto            bool
		probe           platform.EnvProbe
		saved           gameMode
		wayland         bool
		expected        *gameMode
		expectedRestart bool
	}{
		{"WaylandGameUnderX11", platform.BackendX11, true, both, gameMode{}, true, wl(7), true},
		{"X11GameUnderWayland", platform.BackendWayland, true, both, *wl(3), false, x(7), true},
		{"SameModeIsRemembered", platform.BackendX11, true, both, gameMode{}, false, x(7), false},
		{"AlreadyRemembered", platform.BackendWayland, true, both, *wl(7), true, nil, false},
		{"ChosenBackendStays", platform.BackendX11, false, both, gameMode{}, true, nil, false},
		{"NoWaylandOnGNOME", platform.BackendX11, true, gnome, gameMode{}, true, nil, false},
		{"OneGameReportingBothModes", platform.BackendWayland, true, both, *wl(7), false, nil, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			remember, restart := followGame(tc.current, tc.auto, tc.probe, tc.saved, 7, tc.wayland)
			assert.Equal(t, tc.expected, remember)
			assert.Equal(t, tc.expectedRestart, restart)
		})
	}
}

func testFollower(paths *config.Paths, override platform.BackendKind, restarted *bool) gameFollower {
	return gameFollower{
		paths:    paths,
		probe:    platform.EnvProbe{OS: "linux", Display: ":0", WaylandDisplay: "wayland-1"},
		override: func() platform.BackendKind { return override },
		kind:     platform.BackendX11,
		whenIdle: func(fn func()) { fn() },
		restart:  func() { *restarted = true },
	}
}

func TestFollowerRestartsInTheGamesMode(t *testing.T) {
	paths := config.Under(t.TempDir())
	var restarted bool
	reports := make(chan gameReport, 1)
	reports <- gameReport{pid: 7, wayland: true}
	testFollower(&paths, "", &restarted).follow(t.Context(), reports)
	assert.True(t, restarted)
	assert.Equal(t, gameMode{kind: platform.BackendWayland, pid: 7}, loadGameMode(&paths))
}

// A mode chosen in the settings since Divvy started holds: no restart, nothing remembered.
func TestFollowerKeepsAModeChosenSinceStart(t *testing.T) {
	paths := config.Under(t.TempDir())
	var restarted bool
	ctx, cancel := context.WithCancel(t.Context())
	reports := make(chan gameReport)
	done := make(chan struct{})
	go func() {
		defer close(done)
		testFollower(&paths, platform.BackendX11, &restarted).follow(ctx, reports)
	}()
	reports <- gameReport{pid: 7, wayland: true}
	reports <- gameReport{pid: 7, wayland: true} // taken only once the first is handled
	cancel()
	<-done
	assert.False(t, restarted)
	assert.Equal(t, gameMode{}, loadGameMode(&paths))
}

func TestFollowerDoesNotRestartWhileShuttingDown(t *testing.T) {
	paths := config.Under(t.TempDir())
	var restarted bool
	ctx, cancel := context.WithCancel(t.Context())
	g := testFollower(&paths, "", &restarted)
	g.whenIdle = func(fn func()) {
		cancel()
		fn()
	}
	reports := make(chan gameReport, 1)
	reports <- gameReport{pid: 7, wayland: true}
	g.follow(ctx, reports)
	assert.False(t, restarted)
}
