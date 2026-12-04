//go:build linux

package wayland

import (
	"context"
	"errors"
	"sync"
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

// The portal confirms the whole set of shortcuts in one BindShortcuts on one session, and its
// Activated and Deactivated signals fire the hotkeys and end the wait for their release.
func TestShortcutsBindThroughThePortal(t *testing.T) {
	privateSessionBus(t)
	portal := startFakePortal(t)
	s := NewShortcuts("app.divvy")
	defer s.Close()
	events, err := s.Events()
	require.NoError(t, err)
	_, err = s.Events()
	require.ErrorIs(t, err, platform.ErrBackend, "taken once")

	require.NoError(t, s.RegisterAll([]platform.Binding{
		{Action: platform.Action(platform.PriceCheck), Chord: platform.NewChord("KeyD", platform.Ctrl)},
		{Action: platform.ChatAction(0), Chord: platform.NewChord("F5")},
	}))
	require.NoError(t, s.Register(platform.Action(platform.OpenTrade), platform.NewChord("KeyT", platform.Alt)))
	require.Eventually(t, func() bool { return portal.bindCount() == 1 }, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, []portalShortcut{
		{ID: "chat-1", Props: map[string]dbus.Variant{"description": dbus.MakeVariant("Chat command 1"), "preferred_trigger": dbus.MakeVariant("F5")}},
		{ID: "open-trade", Props: map[string]dbus.Variant{"description": dbus.MakeVariant("Open on the trade site"), "preferred_trigger": dbus.MakeVariant("ALT+t")}},
		{ID: "price-check", Props: map[string]dbus.Variant{"description": dbus.MakeVariant("Price check"), "preferred_trigger": dbus.MakeVariant("CTRL+d")}},
	}, portal.lastBind(), "one burst, one bind")
	portal.mu.Lock()
	assert.Equal(t, []string{"app.divvy"}, portal.registered)
	assert.Equal(t, dbus.ObjectPath("/org/freedesktop/portal/desktop/session/1/divvy_1"), portal.lastSession)
	portal.mu.Unlock()
	assert.Empty(t, s.Notes())

	portal.activate("Activated", "price-check")
	select {
	case ev := <-events:
		assert.Equal(t, platform.Action(platform.PriceCheck), ev.Action)
	case <-time.After(5 * time.Second):
		t.Fatal("no hotkey event")
	}
	// Only the Deactivated signal can end this wait, however slowly it arrives.
	setReleaseWait(t, time.Hour)
	released := make(chan struct{})
	go func() {
		s.WaitReleased()
		close(released)
	}()
	portal.activate("Deactivated", "price-check")
	select {
	case <-released:
	case <-time.After(30 * time.Second):
		t.Fatal("still waiting after the release")
	}

	// Later changes rebind on the same session.
	require.NoError(t, s.Unregister(platform.ChatAction(0)))
	require.NoError(t, s.Unregister(platform.ChatAction(5)), "not registered")
	require.Eventually(t, func() bool { return portal.bindCount() == 2 }, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{"open-trade", "price-check"}, shortcutIDs(portal.lastBind()))
	require.NoError(t, s.UnregisterAll())
	require.Eventually(t, func() bool { return portal.bindCount() == 3 }, 5*time.Second, 10*time.Millisecond)
	assert.Empty(t, portal.lastBind())
	portal.mu.Lock()
	assert.Equal(t, 1, portal.creates)
	portal.mu.Unlock()
}

func shortcutIDs(list []portalShortcut) []string {
	ids := make([]string, 0, len(list))
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	return ids
}

// A portal that hands out a request path of its own (one that predates handle_token) is still
// waited on.
func TestShortcutsFollowARequestPathThePortalChose(t *testing.T) {
	privateSessionBus(t)
	portal := startFakePortal(t)
	portal.mu.Lock()
	portal.otherHandle = true
	portal.mu.Unlock()
	s := NewShortcuts("app.divvy")
	defer s.Close()
	require.NoError(t, s.Register(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.Eventually(t, func() bool { return portal.bindCount() == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool {
		s.bindMu.Lock()
		defer s.bindMu.Unlock()
		return s.session != ""
	}, 5*time.Second, 10*time.Millisecond)
	assert.Empty(t, s.Notes())
}

// When the portal or the user refuses, Notes says so, for the settings view to show.
func TestShortcutsReportWhatThePortalRefused(t *testing.T) {
	testCases := []struct {
		name     string
		setup    func(p *fakePortal)
		expected string
	}{
		{
			"Declined",
			func(p *fakePortal) { p.bindCode = 1 },
			"GlobalShortcuts portal: the hotkeys were not granted; allow them in the desktop's shortcut settings",
		},
		{
			"BindFailed",
			func(p *fakePortal) { p.bindErr = dbus.MakeFailedError(errors.New("bad shortcut")) },
			"GlobalShortcuts portal: binding the hotkeys failed: bad shortcut",
		},
		{
			"SessionRefused",
			func(p *fakePortal) { p.createCode = 2 },
			"GlobalShortcuts portal: CreateSession refused (response 2)",
		},
		{
			"NoSession",
			func(p *fakePortal) { p.createResults = map[string]dbus.Variant{} },
			"GlobalShortcuts portal: the portal returned no session",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			privateSessionBus(t)
			portal := startFakePortal(t)
			portal.mu.Lock()
			tc.setup(portal)
			portal.mu.Unlock()
			s := NewShortcuts("app.divvy")
			defer s.Close()
			require.NoError(t, s.Register(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
			require.Eventually(t, func() bool { return len(s.Notes()) > 0 }, 5*time.Second, 10*time.Millisecond)
			assert.Equal(t, []string{tc.expected}, s.Notes())
		})
	}
}

func TestShortcutsWithoutAPortal(t *testing.T) {
	privateSessionBus(t)
	s := NewShortcuts("app.divvy")
	defer s.Close()
	require.NoError(t, s.Register(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.Eventually(t, func() bool { return len(s.Notes()) > 0 }, 5*time.Second, 10*time.Millisecond)
	require.Len(t, s.Notes(), 1)
	assert.Contains(t, s.Notes()[0], "org.freedesktop.portal.Desktop")
}

func TestShortcutsWithoutASessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/divvy-test-bus")
	s := NewShortcuts("app.divvy")
	defer s.Close()
	require.NoError(t, s.Register(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.Eventually(t, func() bool { return len(s.Notes()) > 0 }, 5*time.Second, 10*time.Millisecond)
	assert.Contains(t, s.Notes()[0], "GlobalShortcuts portal: ")
}

// fakePortalKeys binds keys for a portal that delivers the presses (Hyprland).
type fakePortalKeys struct {
	mu    sync.Mutex
	bound []keyBinding
	err   error
}

func (*fakePortalKeys) viaPortal() bool { return true }

func (k *fakePortalKeys) bind(b []keyBinding) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.bound = b
	return k.err
}

func (*fakePortalKeys) run(ctx context.Context, _, _ func(string)) { <-ctx.Done() }

func (k *fakePortalKeys) boundKeys() []keyBinding {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.bound
}

// With a portal that ignores suggested keys, the keys are bound in the compositor once the
// portal granted the shortcuts.
func TestShortcutsBindTheKeysOnceThePortalGrantedThem(t *testing.T) {
	privateSessionBus(t)
	startFakePortal(t)
	keys := &fakePortalKeys{}
	s := newShortcuts("app.divvy", keys)
	require.NoError(t, s.Register(platform.ChatAction(1), platform.NewChord("Digit2", platform.Ctrl)))
	require.Eventually(t, func() bool { return len(keys.boundKeys()) == 1 }, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, []keyBinding{{id: "chat-2", chord: platform.NewChord("Digit2", platform.Ctrl)}}, keys.boundKeys())
	require.NoError(t, s.Close())
}

func TestShortcutsReportKeysTheCompositorRefused(t *testing.T) {
	keys := &fakeKeys{running: make(chan struct{}), stopped: make(chan struct{})}
	failing := &failingKeys{fakeKeys: keys, err: errors.New("no IPC")}
	s := newShortcuts("app.divvy", failing)
	s.mu.Lock()
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	s.mu.Unlock()
	s.bind()
	assert.Equal(t, []string{"Binding the hotkeys in the compositor failed: no IPC"}, s.Notes())
	require.NoError(t, s.Close(), "nothing started, nothing to wait for")
}

type failingKeys struct {
	*fakeKeys
	err error
}

func (k *failingKeys) bind([]keyBinding) error { return k.err }

func TestRegisterAllStopsAtTheFirstBadChord(t *testing.T) {
	s := NewShortcuts("app.divvy")
	defer s.Close()
	// The bind it schedules would otherwise reach whatever session bus a later test sets up.
	t.Cleanup(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.timer.Stop()
	})
	err := s.RegisterAll([]platform.Binding{
		{Action: platform.Action(platform.PriceCheck), Chord: platform.NewChord("KeyD", platform.Ctrl)},
		{Action: platform.Action(platform.OpenSettings), Chord: platform.NewChord("Numpad1")},
		{Action: platform.Action(platform.OpenTrade), Chord: platform.NewChord("KeyT")},
	})
	require.ErrorIs(t, err, platform.ErrInvalidChord)
	s.mu.Lock()
	assert.Len(t, s.desired, 1)
	s.mu.Unlock()
	require.ErrorIs(t, s.Register(platform.Action(platform.OpenSettings), platform.NewChord("KeyD", platform.Ctrl)), platform.ErrHotkeyConflict)
}

func TestShortcutDescriptions(t *testing.T) {
	assert.Equal(t, "Pinned price check", shortcutDescription(platform.Action(platform.PriceCheckPinned)))
	assert.Equal(t, "Open settings", shortcutDescription(platform.Action(platform.OpenSettings)))
	assert.Equal(t, "Stash search 3", shortcutDescription(platform.StashSearchAction(2)))
	assert.Equal(t, "something_new", shortcutDescription(platform.Action("something_new")))
}

// Signals the host did not ask for, or that are malformed, change nothing.
func TestShortcutsIgnoreStrayPortalSignals(t *testing.T) {
	s := NewShortcuts("app.divvy")
	s.bound = map[string]platform.HotkeyAction{"price-check": platform.Action(platform.PriceCheck)}
	answer := make(chan portalResponse, 1)
	s.awaitResponse("/request/1", answer)

	s.handle(&dbus.Signal{Name: requestIface + ".Response", Path: "/request/2", Body: []any{uint32(0), map[string]dbus.Variant{}}})
	s.handle(&dbus.Signal{Name: requestIface + ".Response", Path: "/request/1", Body: []any{uint32(0)}})
	s.handle(&dbus.Signal{Name: shortcutsIface + ".Activated", Body: []any{dbus.ObjectPath("/s")}})
	s.handle(&dbus.Signal{Name: shortcutsIface + ".Activated", Body: []any{dbus.ObjectPath("/s"), uint32(1)}})
	s.handle(&dbus.Signal{Name: shortcutsIface + ".ShortcutsChanged", Body: []any{dbus.ObjectPath("/s"), "price-check"}})
	assert.Empty(t, answer)
	assert.Empty(t, s.events)

	// A second answer to one request is dropped rather than blocking the signal loop.
	resp := &dbus.Signal{Name: requestIface + ".Response", Path: "/request/1", Body: []any{uint32(1), map[string]dbus.Variant{}}}
	s.handle(resp)
	s.handle(resp)
	assert.Equal(t, portalResponse{code: 1, results: map[string]dbus.Variant{}}, <-answer)
	assert.Empty(t, answer)

	// So is a press nobody reads once the buffer is full.
	for range cap(s.events) + 1 {
		s.press("price-check")
	}
	assert.Len(t, s.events, cap(s.events))
}

// Without compositor keys there is nothing to suspend, and suspending twice binds once.
func TestSuspendHotkeysOnlyRebindsOnAChange(t *testing.T) {
	s := NewShortcuts("app.divvy")
	s.SuspendHotkeys(true)
	assert.True(t, s.suspended)

	keys := &countingKeys{}
	s = newShortcuts("app.divvy", keys)
	s.mu.Lock()
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.NoError(t, s.add(platform.Action(platform.OpenSettings), platform.NewChord("KeyS", platform.Ctrl)))
	s.mu.Unlock()
	s.SuspendHotkeys(false)
	assert.Zero(t, keys.binds, "already resumed")
	s.SuspendHotkeys(true)
	s.SuspendHotkeys(true)
	assert.Equal(t, 1, keys.binds)
	assert.Empty(t, keys.last)
	s.SuspendHotkeys(false)
	assert.Equal(t, []string{"open-settings", "price-check"}, []string{keys.last[0].id, keys.last[1].id}, "sorted by id")
	require.NoError(t, s.Close())
}

type countingKeys struct {
	binds int
	last  []keyBinding
}

func (*countingKeys) viaPortal() bool { return false }

func (k *countingKeys) bind(b []keyBinding) error {
	k.binds++
	k.last = b
	return nil
}

func (*countingKeys) run(ctx context.Context, _, _ func(string)) { <-ctx.Done() }

func setReleaseWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := releaseWait
	releaseWait = d
	t.Cleanup(func() { releaseWait = old })
}
