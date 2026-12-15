//go:build linux

package wayland

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Collects a burst of changes (unregister all, then register all) into one bind.
const bindDelay = 150 * time.Millisecond

// releaseWait is how long WaitReleased waits for a hotkey's release. A var so tests can make
// the fallback unreachable and so check that only the release ended the wait.
var releaseWait = time.Second

// keySource takes Divvy's hotkeys from the game: [layerKeys], Divvy's Vulkan layer.
type keySource interface {
	// bind makes the hotkeys exactly these; empty removes them all.
	bind(shortcuts []keyBinding) error
	// run reports each press and release of a shortcut id until ctx is done.
	run(ctx context.Context, press, release func(id string))
}

type keyBinding struct {
	id    string
	chord platform.Chord
}

// Shortcuts is the Wayland-native [platform.HotkeyHost]: Divvy's Vulkan layer takes the hotkeys
// from the game. It reports releases too, so that Divvy types (the copy chord, chat commands)
// only once the hotkey is released.
type Shortcuts struct {
	keys    keySource
	ctx     context.Context
	stop    context.CancelFunc
	keysRun sync.Once
	keysEnd chan struct{}
	// No hotkeys are bound while the game and Divvy's windows lack focus.
	suspended bool

	mu      sync.Mutex
	desired map[platform.HotkeyAction]platform.Chord
	bound   map[string]platform.HotkeyAction // shortcut id -> action, as last bound
	timer   *time.Timer
	notes   []string
	events  chan platform.HotkeyEvent
	taken   bool
	held    map[string]bool
	// released is closed when the last held shortcut is released; nil while none is held.
	released chan struct{}

	// bindMu serialises the binds.
	bindMu sync.Mutex
}

var (
	_ platform.HotkeyHost       = (*Shortcuts)(nil)
	_ platform.HotkeySuspender  = (*Shortcuts)(nil)
	_ platform.LiveCapabilities = (*Shortcuts)(nil)
	_ platform.GameCursor       = (*Shortcuts)(nil)
)

func newShortcuts(keys keySource) *Shortcuts {
	ctx, stop := context.WithCancel(context.Background())
	return &Shortcuts{
		keys:    keys,
		ctx:     ctx,
		stop:    stop,
		keysEnd: make(chan struct{}),
		desired: map[platform.HotkeyAction]platform.Chord{},
		bound:   map[string]platform.HotkeyAction{},
		events:  make(chan platform.HotkeyEvent, 64),
		held:    map[string]bool{},
	}
}

// Register implements [platform.HotkeyHost].
func (s *Shortcuts) Register(action platform.HotkeyAction, chord platform.Chord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.add(action, chord); err != nil {
		return err
	}
	s.schedule()
	return nil
}

// RegisterAll implements [platform.HotkeyHost].
func (s *Shortcuts) RegisterAll(bindings []platform.Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.schedule()
	for _, b := range bindings {
		if err := s.add(b.Action, b.Chord); err != nil {
			return err
		}
	}
	return nil
}

func (s *Shortcuts) add(action platform.HotkeyAction, chord platform.Chord) error {
	if chord.IsUnbound() {
		delete(s.desired, action)
		return nil
	}
	if _, ok := evdevCode(chord.Key); !ok {
		return platform.InvalidChord(chord.String() + ": no key code")
	}
	for other, c := range s.desired {
		if other != action && c.Equal(chord) {
			return platform.HotkeyConflict(chord.String())
		}
	}
	s.desired[action] = chord
	return nil
}

// Unregister implements [platform.HotkeyHost].
func (s *Shortcuts) Unregister(action platform.HotkeyAction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.desired[action]; ok {
		delete(s.desired, action)
		s.schedule()
	}
	return nil
}

// UnregisterAll implements [platform.HotkeyHost].
func (s *Shortcuts) UnregisterAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.desired)
	s.schedule()
	return nil
}

// Events implements [platform.HotkeyHost].
func (s *Shortcuts) Events() (<-chan platform.HotkeyEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken {
		return nil, platform.Backend("hotkey events already taken")
	}
	s.taken = true
	return s.events, nil
}

// Notes implements [platform.HotkeyHost]: what went wrong binding the hotkeys after Register
// returned.
func (s *Shortcuts) Notes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.notes)
}

func (s *Shortcuts) schedule() {
	// Called with s.mu held.
	if s.timer == nil {
		s.timer = time.AfterFunc(bindDelay, s.bind)
		return
	}
	s.timer.Reset(bindDelay)
}

func (s *Shortcuts) setNotes(notes ...string) {
	s.mu.Lock()
	s.notes = notes
	s.mu.Unlock()
}

func (s *Shortcuts) bind() {
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	s.bindKeys()
}

func (s *Shortcuts) bindKeys() {
	// Called with s.bindMu held.
	if s.keys == nil {
		return
	}
	s.mu.Lock()
	list := make([]keyBinding, 0, len(s.desired))
	bound := make(map[string]platform.HotkeyAction, len(s.desired))
	for action, chord := range s.desired {
		id := shortcutID(action)
		bound[id] = action
		if !s.suspended {
			list = append(list, keyBinding{id: id, chord: chord})
		}
	}
	s.bound = bound
	s.mu.Unlock()
	slices.SortFunc(list, func(a, b keyBinding) int { return strings.Compare(a.id, b.id) })
	if err := s.keys.bind(list); err != nil {
		slog.Error("hotkeys: binding them failed", "err", err)
		s.setNotes(fmt.Sprintf("Binding the hotkeys failed: %v", err))
		return
	}
	s.setNotes()
	s.keysRun.Do(func() {
		go func() {
			defer close(s.keysEnd)
			s.keys.run(s.ctx, s.press, s.release)
		}()
	})
}

// SuspendHotkeys implements [platform.HotkeySuspender]: it removes the bindings, or puts them
// back.
func (s *Shortcuts) SuspendHotkeys(suspend bool) {
	s.mu.Lock()
	changed := s.suspended != suspend
	s.suspended = suspend
	s.mu.Unlock()
	if !changed || s.keys == nil {
		return
	}
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	s.bindKeys()
}

// LiveCapabilities implements [platform.LiveCapabilities]. With the Vulkan layer, the hotkeys
// and the passive hook work only while a game that loaded it is connected, and covering the
// game's monitor follows the game while the game is as large as that monitor.
func (s *Shortcuts) LiveCapabilities(caps platform.Capabilities) platform.Capabilities {
	l, ok := s.keys.(*layerKeys)
	if !ok {
		return caps
	}
	connected, covers := l.connected(), l.coversOutput()
	caps.GlobalHotkeys = caps.GlobalHotkeys && connected
	caps.PassiveHook = caps.PassiveHook && connected
	caps.WindowTracking = caps.WindowTracking || covers
	caps.Notes = slices.DeleteFunc(caps.Notes, func(note string) bool {
		return connected && note == noteLayer || covers && note == noteTracking
	})
	return caps
}

// Close stops taking hotkeys from the game; Divvy calls it when it quits.
func (s *Shortcuts) Close() error {
	s.stop()
	started := true
	s.keysRun.Do(func() { started = false })
	if started {
		select {
		case <-s.keysEnd:
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

func (s *Shortcuts) press(id string) {
	s.mu.Lock()
	action, known := s.bound[id]
	if known {
		// Held before the event goes out, so the keystrokes it leads to wait for the release.
		s.held[id] = true
		if s.released == nil {
			s.released = make(chan struct{})
		}
	}
	s.mu.Unlock()
	if !known {
		return
	}
	select {
	case s.events <- platform.HotkeyEvent{Action: action}:
	default: // the consumer is stuck; drop the press rather than block
	}
}

func (s *Shortcuts) release(id string) {
	s.mu.Lock()
	delete(s.held, id)
	s.releaseAllIfNoneHeld()
	s.mu.Unlock()
}

func (s *Shortcuts) releaseAllIfNoneHeld() {
	// Called with s.mu held; wakes the keystrokes waiting in WaitReleased.
	if len(s.held) == 0 && s.released != nil {
		close(s.released)
		s.released = nil
	}
}

// WaitReleased returns once no shortcut is held, or after releaseWait. A release that never
// comes then counts as one, so later keystrokes do not wait again.
func (s *Shortcuts) WaitReleased() {
	s.mu.Lock()
	released := s.released
	s.mu.Unlock()
	if released == nil {
		return
	}
	select {
	case <-released:
	case <-time.After(releaseWait):
		s.mu.Lock()
		clear(s.held)
		s.releaseAllIfNoneHeld()
		s.mu.Unlock()
	}
}

func shortcutID(a platform.HotkeyAction) string {
	// It names the action, so it stays the same when the chord changes.
	id := strings.ReplaceAll(string(a.Kind), "_", "-")
	if a.Kind == platform.Chat || a.Kind == platform.StashSearch {
		id += "-" + strconv.Itoa(int(a.Index)+1)
	}
	return id
}

// GameCursor implements [platform.GameCursor] through Divvy's Vulkan layer.
func (s *Shortcuts) GameCursor() (x, y float64, ok bool) {
	l, ok := s.keys.(*layerKeys)
	if !ok {
		return 0, 0, false
	}
	return l.gameCursor()
}
