//go:build linux

package wayland

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestShortcutIDs(t *testing.T) {
	testCases := []struct {
		name     string
		action   platform.HotkeyAction
		expected string
	}{
		{"PriceCheck", platform.Action(platform.PriceCheck), "price-check"},
		{"Pinned", platform.Action(platform.PriceCheckPinned), "price-check-pinned"},
		{"Settings", platform.Action(platform.OpenSettings), "open-settings"},
		{"Chat", platform.ChatAction(0), "chat-1"},
		{"Stash", platform.StashSearchAction(2), "stash-search-3"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, shortcutID(tc.action))
		})
	}
}

func TestShortcutsRefuseConflictsAndUnknownKeys(t *testing.T) {
	s := newShortcuts(nil)
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)), "same action again")
	require.ErrorIs(t, s.add(platform.Action(platform.OpenSettings), platform.NewChord("KeyD", platform.Ctrl)), platform.ErrHotkeyConflict)
	require.ErrorIs(t, s.add(platform.Action(platform.OpenSettings), platform.NewChord("Numpad1")), platform.ErrInvalidChord)
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.UnboundChord()))
	assert.Empty(t, s.desired, "an unbound chord removes the action")
}

// A press fires its action at once; keystrokes then wait until the shortcut is released, so
// the hotkey's own keys are up when Divvy types.
func TestKeystrokesWaitForTheShortcutRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newShortcuts(nil)
		s.bound = map[string]platform.HotkeyAction{"price-check": platform.Action(platform.PriceCheck)}
		events, err := s.Events()
		require.NoError(t, err)

		s.press("not-divvys")
		s.press("price-check")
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
		s.release("price-check")
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("still waiting after the release")
		}
		s.WaitReleased() // nothing held: returns at once
	})
}

// A release that never comes delays keystrokes once, by releaseWait, and not again.
func TestWaitReleasedGivesUpWithoutARelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newShortcuts(nil)
		s.bound = map[string]platform.HotkeyAction{"price-check": platform.Action(platform.PriceCheck)}
		_, err := s.Events()
		require.NoError(t, err)
		s.press("price-check")

		start := time.Now()
		s.WaitReleased()
		assert.Equal(t, releaseWait, time.Since(start))
		start = time.Now()
		s.WaitReleased()
		assert.Zero(t, time.Since(start))
	})
}

func TestAPressNobodyReadsIsDropped(t *testing.T) {
	s := newShortcuts(nil)
	s.bound = map[string]platform.HotkeyAction{"price-check": platform.Action(platform.PriceCheck)}
	for range cap(s.events) + 1 {
		s.press("price-check")
	}
	assert.Len(t, s.events, cap(s.events))
}

// fakeKeys binds the keys and delivers their presses, as the layer does.
type fakeKeys struct {
	mu             sync.Mutex
	bound          []keyBinding
	binds          int
	press, release func(string)
	running        chan struct{}
	stopped        chan struct{}
}

func newFakeKeys() *fakeKeys {
	return &fakeKeys{running: make(chan struct{}), stopped: make(chan struct{})}
}

func (k *fakeKeys) bind(b []keyBinding) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.binds++
	k.bound = b
	return nil
}

func (k *fakeKeys) state() (binds int, ids []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, b := range k.bound {
		ids = append(ids, b.id)
	}
	return k.binds, ids
}

func (k *fakeKeys) run(ctx context.Context, press, release func(string)) {
	k.press, k.release = press, release
	close(k.running)
	<-ctx.Done()
	close(k.stopped)
}

// The keys' presses and releases fire hotkeys and hold keystrokes back.
func TestShortcutsTakeTheKeysPressesAndReleases(t *testing.T) {
	keys := newFakeKeys()
	s := newShortcuts(keys)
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

func TestShortcutsReportKeysThatCouldNotBeBound(t *testing.T) {
	failing := &failingKeys{fakeKeys: newFakeKeys(), err: errors.New("no layer")}
	s := newShortcuts(failing)
	s.mu.Lock()
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	s.mu.Unlock()
	s.bind()
	assert.Equal(t, []string{"Binding the hotkeys failed: no layer"}, s.Notes())
	require.NoError(t, s.Close(), "nothing started, nothing to wait for")
}

type failingKeys struct {
	*fakeKeys
	err error
}

func (k *failingKeys) bind([]keyBinding) error { return k.err }

func TestRegisterAllStopsAtTheFirstBadChord(t *testing.T) {
	s := newShortcuts(nil)
	defer s.Close()
	err := s.RegisterAll([]platform.Binding{
		{Action: platform.Action(platform.PriceCheck), Chord: platform.NewChord("KeyD", platform.Ctrl)},
		{Action: platform.Action(platform.OpenSettings), Chord: platform.NewChord("Numpad1")},
		{Action: platform.Action(platform.OpenTrade), Chord: platform.NewChord("KeyT")},
	})
	require.ErrorIs(t, err, platform.ErrInvalidChord)
	s.mu.Lock()
	assert.Len(t, s.desired, 1)
	s.mu.Unlock()
	require.NoError(t, s.RegisterAll([]platform.Binding{{Action: platform.Action(platform.OpenTrade), Chord: platform.NewChord("KeyT")}}))
	require.ErrorIs(t, s.Register(platform.Action(platform.OpenSettings), platform.NewChord("KeyD", platform.Ctrl)), platform.ErrHotkeyConflict)
}

// Suspended, no keys are bound; resumed, all of them again, and only on a change.
func TestSuspendHotkeysRebindsOnlyOnAChange(t *testing.T) {
	keys := newFakeKeys()
	s := newShortcuts(keys)
	s.mu.Lock()
	require.NoError(t, s.add(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	require.NoError(t, s.add(platform.Action(platform.OpenSettings), platform.NewChord("KeyS", platform.Ctrl)))
	s.mu.Unlock()
	s.SuspendHotkeys(false)
	assert.Zero(t, keys.binds, "already resumed")
	s.SuspendHotkeys(true)
	s.SuspendHotkeys(true)
	assert.Equal(t, 1, keys.binds)
	assert.Empty(t, keys.bound)
	s.SuspendHotkeys(false)
	assert.Equal(t, []string{"open-settings", "price-check"}, []string{keys.bound[0].id, keys.bound[1].id}, "sorted by id")
	require.NoError(t, s.Close())
}

// Changes to the hotkeys bind them once, bindDelay after the last of them.
func TestShortcutsRebindAfterTheLastChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		keys := newFakeKeys()
		s := newShortcuts(keys)
		after := func(d time.Duration) (int, []string) {
			time.Sleep(d)
			synctest.Wait()
			return keys.state()
		}

		require.NoError(t, s.Register(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
		time.Sleep(bindDelay / 2)
		require.NoError(t, s.Register(platform.Action(platform.OpenSettings), platform.NewChord("KeyS", platform.Ctrl)))
		binds, _ := after(bindDelay / 2)
		assert.Zero(t, binds, "a change restarts the wait")
		binds, ids := after(bindDelay / 2)
		assert.Equal(t, 1, binds)
		assert.Equal(t, []string{"open-settings", "price-check"}, ids)

		require.NoError(t, s.Unregister(platform.Action(platform.OpenTrade)))
		binds, _ = after(bindDelay)
		assert.Equal(t, 1, binds, "removing an unbound action changes nothing")

		require.NoError(t, s.Unregister(platform.Action(platform.OpenSettings)))
		_, ids = after(bindDelay)
		assert.Equal(t, []string{"price-check"}, ids)

		require.NoError(t, s.UnregisterAll())
		_, ids = after(bindDelay)
		assert.Empty(t, ids)
		require.NoError(t, s.Close())
	})
}

func TestShortcutsHandOutTheirEventsOnce(t *testing.T) {
	s := newShortcuts(nil)
	_, err := s.Events()
	require.NoError(t, err)
	_, err = s.Events()
	require.ErrorIs(t, err, platform.ErrBackend)
}

func TestShortcutsWithoutTheLayer(t *testing.T) {
	s := newShortcuts(newFakeKeys())
	_, _, ok := s.GameCursor()
	assert.False(t, ok)
	caps := platform.Capabilities{GlobalHotkeys: true, Notes: []string{noteLayer}}
	assert.Equal(t, caps, s.LiveCapabilities(caps))

	none := newShortcuts(nil)
	require.NoError(t, none.Register(platform.Action(platform.PriceCheck), platform.NewChord("KeyD", platform.Ctrl)))
	none.bind()
	none.SuspendHotkeys(true)
	assert.Empty(t, none.Notes(), "nothing to bind them with")
}

type stuckKeys struct {
	*fakeKeys
	unstick chan struct{}
}

func (k stuckKeys) run(context.Context, func(string), func(string)) { <-k.unstick }

// Close waits for the keys to stop, but not forever.
func TestShortcutsCloseGivesUpOnKeysThatDoNotStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		keys := stuckKeys{newFakeKeys(), make(chan struct{})}
		s := newShortcuts(keys)
		s.bind()
		start := time.Now()
		require.NoError(t, s.Close())
		assert.Equal(t, 2*time.Second, time.Since(start))
		close(keys.unstick)
	})
}
