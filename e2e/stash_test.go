//go:build e2e

package e2e

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Ctrl + wheel over the game: the app's passive hook sees it and sends the game an arrow key.
func TestStashTabScroll(t *testing.T) {
	if runtime.GOOS == "linux" && !isX11() {
		t.Skip("native Wayland takes Ctrl + wheel from the Vulkan layer, which the fake game does not load")
	}
	session := newSession(t)
	// The mouse is hooked at startup, so the setting has to be there before the app is.
	require.NoError(t, os.WriteFile(session.SettingsFile(),
		[]byte("version = 1\n\n[ui]\nonboarding_done = true\n\n[stash]\nctrl_scroll_tabs = true\n"), 0o644))
	app := session.Start(t)
	app.WaitOverlayLoaded(t)
	game := startGame(t, fixture("rare-ring.txt"), "--log-keys")
	focusGame(t)
	app.WaitState(t, "the game focused", timeout(), func(s appState) bool { return s.CanCopy })

	ctrlWheelUp(t)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case l := <-game.lines:
			// The modifier differs: macOS sends Cmd where the others send Ctrl.
			if strings.HasPrefix(l, "KEY ") && strings.HasSuffix(l, "ArrowLeft") {
				return
			}
		case <-deadline:
			t.Fatal("the game never got the arrow key")
		}
	}
}
