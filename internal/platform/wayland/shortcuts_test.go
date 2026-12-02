//go:build linux

package wayland

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestShortcutIDsAndTriggers(t *testing.T) {
	testCases := []struct {
		name            string
		action          platform.HotkeyAction
		chord           platform.Chord
		expectedID      string
		expectedTrigger string
	}{
		{"PriceCheck", platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl), "price-check", "CTRL+d"},
		{"Pinned", platform.Action(platform.PriceCheckPinned), platform.NewChord("KeyD", platform.Alt, platform.Ctrl), "price-check-pinned", "CTRL+ALT+d"},
		{"Settings", platform.Action(platform.OpenSettings), platform.NewChord("Space", platform.Ctrl), "open-settings", "CTRL+space"},
		{"Chat", platform.ChatAction(0), platform.NewChord("F5"), "chat-1", "F5"},
		{"Stash", platform.StashSearchAction(2), platform.NewChord("Digit3", platform.Shift, platform.Meta), "stash-search-3", "SHIFT+LOGO+3"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedID, shortcutID(tc.action))
			trigger, ok := portalTrigger(tc.chord)
			require.True(t, ok)
			assert.Equal(t, tc.expectedTrigger, trigger)
		})
	}
}

func TestShortcutsRefuseConflictsAndUnknownKeys(t *testing.T) {
	s := NewShortcuts("app.divvy")
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)), "same action again")
	require.ErrorIs(t, s.add(platform.Action(platform.OpenSettings), platform.NewChord("KeyD", platform.Ctrl)), platform.ErrHotkeyConflict)
	require.ErrorIs(t, s.add(platform.Action(platform.OpenSettings), platform.NewChord("Numpad1")), platform.ErrInvalidChord)
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.UnboundChord()))
	assert.Empty(t, s.desired, "an unbound chord removes the action")
}

func shortcutSignal(member, id string) *dbus.Signal {
	return &dbus.Signal{
		Name: shortcutsIface + "." + member,
		Body: []any{dbus.ObjectPath("/org/freedesktop/portal/desktop/session/1_1/divvy_1"), id, uint64(0), map[string]dbus.Variant{}},
	}
}

// A press fires its action at once; keystrokes then wait until the shortcut is released, so
// the hotkey's own keys are up when Divvy types.
func TestKeystrokesWaitForTheShortcutRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewShortcuts("app.divvy")
		s.bound = map[string]platform.HotkeyAction{"price-check": platform.Action(platform.PriceCheck)}
		events, err := s.Events()
		require.NoError(t, err)

		s.handle(shortcutSignal("Activated", "other-app-shortcut"))
		s.handle(shortcutSignal("Activated", "price-check"))
		require.Len(t, events, 1, "unknown shortcut ids are ignored")
		assert.Equal(t, platform.Action(platform.PriceCheck), (<-events).Action)

		done := make(chan struct{})
		go func() {
			s.WaitReleased()
			close(done)
		}()
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("typed while the hotkey was held")
		default:
		}
		s.handle(shortcutSignal("Deactivated", "price-check"))
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("still waiting after the release")
		}
		s.WaitReleased() // nothing held: returns at once
	})
}

// A desktop that never sends Deactivated delays keystrokes once, by releaseWait, and not again.
func TestWaitReleasedGivesUpWithoutARelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewShortcuts("app.divvy")
		s.bound = map[string]platform.HotkeyAction{"price-check": platform.Action(platform.PriceCheck)}
		_, err := s.Events()
		require.NoError(t, err)
		s.handle(shortcutSignal("Activated", "price-check"))

		start := time.Now()
		s.WaitReleased()
		assert.Equal(t, releaseWait, time.Since(start))
		start = time.Now()
		s.WaitReleased()
		assert.Zero(t, time.Since(start))
	})
}

// fakeKeys is a compositor that binds the keys and delivers the presses itself (no portal).
type fakeKeys struct {
	bound          []keyBinding
	press, release func(string)
	running        chan struct{}
	stopped        chan struct{}
}

func (*fakeKeys) viaPortal() bool { return false }

func (k *fakeKeys) bind(b []keyBinding) error {
	k.bound = b
	return nil
}

func (k *fakeKeys) run(ctx context.Context, press, release func(string)) {
	k.press, k.release = press, release
	close(k.running)
	<-ctx.Done()
	close(k.stopped)
}

// Without the portal, the compositor's IPC binds the keys and reports their presses and
// releases, which fire hotkeys and hold keystrokes back as the portal's signals do.
func TestCompositorDeliveredShortcuts(t *testing.T) {
	keys := &fakeKeys{running: make(chan struct{}), stopped: make(chan struct{})}
	s := newShortcuts("app.divvy", keys)
	events, err := s.Events()
	require.NoError(t, err)
	s.mu.Lock()
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	s.mu.Unlock()
	s.bind()
	require.Equal(t, []keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}, keys.bound)
	<-keys.running

	keys.press("price-check")
	assert.Equal(t, platform.Action(platform.PriceCheck), (<-events).Action)
	released := make(chan struct{})
	go func() {
		s.WaitReleased()
		close(released)
	}()
	keys.release("price-check")
	select {
	case <-released:
	case <-time.After(time.Second / 2):
		t.Fatal("still waiting after the release")
	}

	require.NoError(t, s.Close())
	<-keys.stopped
}

// Suspended, the compositor binds none of the keys; resumed, all of them again.
func TestSuspendedShortcutsReleaseTheirKeys(t *testing.T) {
	keys := &fakeKeys{running: make(chan struct{}), stopped: make(chan struct{})}
	s := newShortcuts("app.divvy", keys)
	s.mu.Lock()
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	s.mu.Unlock()
	s.bind()
	require.Len(t, keys.bound, 1)

	s.SuspendHotkeys(true)
	assert.Empty(t, keys.bound)
	s.SuspendHotkeys(false)
	assert.Len(t, keys.bound, 1)
	require.NoError(t, s.Close())
}
