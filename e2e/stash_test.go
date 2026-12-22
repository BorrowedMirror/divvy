//go:build e2e

package e2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Ctrl + wheel over the game: the app's passive hook sees it and sends the game one arrow key for
// each notch, for as long as the player holds Ctrl, however many pointers the game holds.
func TestStashTabScroll(t *testing.T) {
	session := newSession(t)
	// The mouse is hooked at startup, so the setting has to be there before the app is.
	require.NoError(t, os.WriteFile(session.SettingsFile(),
		[]byte("version = 1\n\n[ui]\nonboarding_done = true\n\n[stash]\nctrl_scroll_tabs = true\n"), 0o644))
	app := session.Start(t)
	app.WaitOverlayLoaded(t)
	args := []string{"--log-keys"}
	if waylandNative() {
		// Native Wayland takes Ctrl + wheel from the Vulkan layer the app installs, which loads
		// into Path of Exile 2 (told apart by its Steam app id) drawing through Vulkan. GE-Proton's
		// Steam overlay layer holds a pointer of its own in the game.
		t.Setenv("SteamGameId", "2694490")
		args = append(args, "--vulkan", "--overlay-pointer")
	}
	game := startGame(t, fixture("rare-ring.txt"), args...)
	focusGame(t)
	app.WaitState(t, "the game focused", timeout(), func(s appState) bool { return s.CanCopy })

	turn := ctrlWheel(t)
	// The modifier differs (macOS sends Cmd where the others send Ctrl, and Wayland none), so only
	// the key is kept.
	nextArrow := func(within time.Duration) string {
		t.Helper()
		deadline := time.After(within)
		for {
			select {
			case l := <-game.lines:
				if k, ok := strings.CutPrefix(l, "KEY "); ok && strings.Contains(k, "Arrow") {
					return k[strings.LastIndex(k, "+")+1:]
				}
			case <-deadline:
				return ""
			}
		}
	}
	// The first notch can come before the app follows the game's wheel (on Wayland the layer
	// takes the game's new pointer on a later frame), so it is turned again until one arrives.
	first := ""
	require.True(t, poll(timeout(), 0, func() bool {
		turn(true)
		first = nextArrow(2 * time.Second)
		return first != ""
	}), "the game never got an arrow key")
	require.Equal(t, "ArrowLeft", first)
	// More notches with Ctrl still down, each after the app's keys for the one before have
	// reached the game. The arrows come in order, so an extra one from a notch counted twice is
	// what the next notch gets.
	for i, up := range []bool{false, true, false} {
		turn(up)
		want := "ArrowRight"
		if up {
			want = "ArrowLeft"
		}
		require.Equal(t, want, nextArrow(10*time.Second), "notch %d after the first", i+1)
	}
}
