//go:build linux

package wayland

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const (
	portalService  = "org.freedesktop.portal.Desktop"
	portalPath     = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	shortcutsIface = "org.freedesktop.portal.GlobalShortcuts"
	requestIface   = "org.freedesktop.portal.Request"
	registryMethod = "org.freedesktop.host.portal.Registry.Register"

	// Collects a burst of changes (unregister all, then register all) into one BindShortcuts,
	// which may show the user a dialog.
	bindDelay = 150 * time.Millisecond
	// Long enough for the user to answer a portal dialog.
	responseTimeout = 30 * time.Second
)

// releaseWait is how long WaitReleased waits for a Deactivated signal. A var so tests can make
// the fallback unreachable and so check that only the signal ended the wait.
var releaseWait = time.Second

// Shortcuts is a [platform.HotkeyHost] over the XDG GlobalShortcuts portal, on a D-Bus
// connection of its own: the portal sends a session's Activated and Deactivated signals only to
// the connection that created it, and Divvy needs Deactivated so that it types (the copy chord,
// chat commands) only once the hotkey is released. A compositor that keeps one key state for
// every keyboard, such as Hyprland, would otherwise merge the held hotkey into the typed chord.
type Shortcuts struct {
	appID string
	// Binds the keys in the compositor, where it can (see [compositorKeys]); nil leaves them to
	// the portal.
	keys    compositorKeys
	ctx     context.Context
	stop    context.CancelFunc
	keysRun sync.Once
	keysEnd chan struct{}
	// The compositor's bindings are removed while the game and Divvy's windows lack focus.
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

	// bindMu serialises the session and the binds; the fields below are only used under it,
	// except pending, which the signal goroutine also reads.
	bindMu  sync.Mutex
	conn    *dbus.Conn
	session dbus.ObjectPath
	seq     int
	pmu     sync.Mutex
	pending map[dbus.ObjectPath]chan portalResponse
}

type portalResponse struct {
	code    uint32
	results map[string]dbus.Variant
}

var (
	_ platform.HotkeyHost      = (*Shortcuts)(nil)
	_ platform.HotkeySuspender = (*Shortcuts)(nil)
)

// NewShortcuts returns a host that identifies itself to the portal as appID (the app's
// desktop file name without .desktop). Nothing talks to the portal before the first binding.
func NewShortcuts(appID string) *Shortcuts {
	return newShortcuts(appID, nil)
}

func newShortcuts(appID string, keys compositorKeys) *Shortcuts {
	ctx, stop := context.WithCancel(context.Background())
	return &Shortcuts{
		appID:   appID,
		keys:    keys,
		ctx:     ctx,
		stop:    stop,
		keysEnd: make(chan struct{}),
		desired: map[platform.HotkeyAction]platform.Chord{},
		bound:   map[string]platform.HotkeyAction{},
		events:  make(chan platform.HotkeyEvent, 64),
		held:    map[string]bool{},
		pending: map[dbus.ObjectPath]chan portalResponse{},
	}
}

// Register implements [platform.HotkeyHost]. The portal only takes the chord as a suggestion:
// the desktop, or the user, decides the key that fires the shortcut.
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
	if _, ok := portalTrigger(chord); !ok {
		return platform.InvalidChord(chord.String() + ": no portal key name")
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

// Notes implements [platform.HotkeyHost]: what went wrong with the portal after Register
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
	if s.keys != nil && !s.keys.viaPortal() {
		s.bindKeys()
		return
	}
	if err := s.ensureSession(); err != nil {
		slog.Error("global shortcuts: portal session failed", "err", err)
		s.setNotes(fmt.Sprintf("GlobalShortcuts portal: %v", err))
		return
	}

	type shortcut struct {
		ID    string
		Props map[string]dbus.Variant
	}
	s.mu.Lock()
	list := make([]shortcut, 0, len(s.desired))
	bound := make(map[string]platform.HotkeyAction, len(s.desired))
	for action, chord := range s.desired {
		id := shortcutID(action)
		trigger, _ := portalTrigger(chord)
		bound[id] = action
		list = append(list, shortcut{ID: id, Props: map[string]dbus.Variant{
			"description":       dbus.MakeVariant(shortcutDescription(action)),
			"preferred_trigger": dbus.MakeVariant(trigger),
		}})
	}
	s.bound = bound
	s.mu.Unlock()
	slices.SortFunc(list, func(a, b shortcut) int { return strings.Compare(a.ID, b.ID) })

	resp, err := s.request("BindShortcuts", map[string]dbus.Variant{}, s.session, list, "")
	switch {
	case err != nil:
		slog.Error("global shortcuts: binding failed", "err", err)
		s.setNotes(fmt.Sprintf("GlobalShortcuts portal: binding the hotkeys failed: %v", err))
	case resp.code != 0:
		// 1: the user declined the portal's dialog; 2: it ended another way.
		slog.Warn("global shortcuts: the portal did not grant the hotkeys", "response", resp.code)
		s.setNotes("GlobalShortcuts portal: the hotkeys were not granted; allow them in the desktop's shortcut settings")
	default:
		s.setNotes()
		s.bindKeys()
	}
}

// bindKeys binds the shortcuts' keys in the compositor, and keeps them bound there.
func (s *Shortcuts) bindKeys() {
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
	if !s.keys.viaPortal() {
		s.bound = bound
	}
	s.mu.Unlock()
	slices.SortFunc(list, func(a, b keyBinding) int { return strings.Compare(a.id, b.id) })
	if err := s.keys.bind(list); err != nil {
		slog.Error("global shortcuts: binding the keys in the compositor failed", "err", err)
		s.setNotes(fmt.Sprintf("Binding the hotkeys in the compositor failed: %v", err))
		return
	}
	s.keysRun.Do(func() {
		go func() {
			defer close(s.keysEnd)
			s.keys.run(s.ctx, s.press, s.release)
		}()
	})
}

// SuspendHotkeys implements [platform.HotkeySuspender]: it removes the compositor's bindings, or
// puts them back.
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

// Close removes the keys Divvy bound in the compositor; Divvy calls it when it quits.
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

func (s *Shortcuts) ensureSession() error {
	if s.session != "" {
		return nil
	}
	if s.conn == nil {
		conn, err := dbus.ConnectSessionBus()
		if err != nil {
			return err
		}
		signals := make(chan *dbus.Signal, 32)
		conn.Signal(signals)
		for _, m := range []struct{ iface, member string }{
			{requestIface, "Response"}, {shortcutsIface, "Activated"}, {shortcutsIface, "Deactivated"},
		} {
			if err := conn.AddMatchSignal(dbus.WithMatchInterface(m.iface), dbus.WithMatchMember(m.member)); err != nil {
				_ = conn.Close()
				return err
			}
		}
		go s.receive(signals)
		// An app outside a sandbox is identified by registering on the connection that makes its
		// requests (xdg-desktop-portal 1.19 and later); older portals lack the registry, and a
		// session then fails only if the portal also needs the id.
		if err := conn.Object(portalService, portalPath).Call(registryMethod, 0, s.appID, map[string]dbus.Variant{}).Err; err != nil {
			slog.Debug("portal app registration", "err", err)
		}
		s.conn = conn
	}
	resp, err := s.request("CreateSession", map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant(s.token()),
	})
	if err != nil {
		return err
	}
	if resp.code != 0 {
		return fmt.Errorf("CreateSession refused (response %d)", resp.code)
	}
	handle, _ := resp.results["session_handle"].Value().(string)
	if handle == "" {
		return errors.New("the portal returned no session")
	}
	s.session = dbus.ObjectPath(handle)
	return nil
}

func (s *Shortcuts) token() string {
	s.seq++
	return "divvy_" + strconv.Itoa(s.seq)
}

// request calls a portal method that answers with a Request.Response signal and waits for that
// answer.
func (s *Shortcuts) request(method string, options map[string]dbus.Variant, args ...any) (portalResponse, error) {
	token := s.token()
	options["handle_token"] = dbus.MakeVariant(token)
	// The response can arrive before the call returns its request path, so wait on the path
	// the portal will use (derived from the token) from the start.
	sender := strings.ReplaceAll(strings.TrimPrefix(s.conn.Names()[0], ":"), ".", "_")
	expected := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sender + "/" + token)
	answer := make(chan portalResponse, 1)
	s.awaitResponse(expected, answer)
	defer s.forgetResponse(expected)

	var handle dbus.ObjectPath
	call := s.conn.Object(portalService, portalPath).Call(shortcutsIface+"."+method, 0, append(args, options)...)
	if err := call.Store(&handle); err != nil {
		return portalResponse{}, err
	}
	if handle != expected {
		s.awaitResponse(handle, answer)
		defer s.forgetResponse(handle)
	}
	select {
	case resp := <-answer:
		return resp, nil
	case <-time.After(responseTimeout):
		return portalResponse{}, fmt.Errorf("no answer to %s", method)
	}
}

func (s *Shortcuts) awaitResponse(path dbus.ObjectPath, answer chan portalResponse) {
	s.pmu.Lock()
	s.pending[path] = answer
	s.pmu.Unlock()
}

func (s *Shortcuts) forgetResponse(path dbus.ObjectPath) {
	s.pmu.Lock()
	delete(s.pending, path)
	s.pmu.Unlock()
}

func (s *Shortcuts) receive(signals <-chan *dbus.Signal) {
	for sig := range signals {
		s.handle(sig)
	}
}

func (s *Shortcuts) handle(sig *dbus.Signal) {
	switch sig.Name {
	case requestIface + ".Response":
		s.pmu.Lock()
		answer, ok := s.pending[sig.Path]
		s.pmu.Unlock()
		if !ok || len(sig.Body) < 2 {
			return
		}
		code, _ := sig.Body[0].(uint32)
		results, _ := sig.Body[1].(map[string]dbus.Variant)
		select {
		case answer <- portalResponse{code: code, results: results}:
		default:
		}
	case shortcutsIface + ".Activated":
		// Activated(o session_handle, s shortcut_id, t timestamp, a{sv} options)
		if id, ok := shortcutArg(sig); ok {
			s.press(id)
		}
	case shortcutsIface + ".Deactivated":
		if id, ok := shortcutArg(sig); ok {
			s.release(id)
		}
	}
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

func shortcutArg(sig *dbus.Signal) (string, bool) {
	if len(sig.Body) < 2 {
		return "", false
	}
	id, ok := sig.Body[1].(string)
	return id, ok
}

// WaitReleased returns once no shortcut is held, or after releaseWait. A desktop that never
// sends Deactivated then counts as released, so later keystrokes do not wait again.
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
	// The desktop shows the id and lets the user bind it (in Hyprland, app.divvy:price-check),
	// so it names the action and stays the same when the chord changes.
	id := strings.ReplaceAll(string(a.Kind), "_", "-")
	if a.Kind == platform.Chat || a.Kind == platform.StashSearch {
		id += "-" + strconv.Itoa(int(a.Index)+1)
	}
	return id
}

func shortcutDescription(a platform.HotkeyAction) string {
	switch a.Kind {
	case platform.PriceCheck:
		return "Price check"
	case platform.PriceCheckPinned:
		return "Pinned price check"
	case platform.OpenSettings:
		return "Open settings"
	case platform.OpenTrade:
		return "Open on the trade site"
	case platform.Chat:
		return fmt.Sprintf("Chat command %d", int(a.Index)+1)
	case platform.StashSearch:
		return fmt.Sprintf("Stash search %d", int(a.Index)+1)
	}
	return string(a.Kind)
}

func portalTrigger(c platform.Chord) (string, bool) {
	// The portal's shortcut syntax: CTRL, ALT, SHIFT and LOGO, then the key's XKB keysym name,
	// joined with +.
	key, ok := keysymNames[c.Key]
	if !ok {
		return "", false
	}
	var parts []string
	for _, m := range []struct {
		mod  platform.KeyModifier
		name string
	}{{platform.Ctrl, "CTRL"}, {platform.Alt, "ALT"}, {platform.Shift, "SHIFT"}, {platform.Meta, "LOGO"}} {
		if slices.Contains(c.Modifiers, m.mod) {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, key), "+"), true
}

var keysymNames = func() map[string]string {
	m := map[string]string{
		"Backquote": "grave", "Minus": "minus", "Equal": "equal", "BracketLeft": "bracketleft",
		"BracketRight": "bracketright", "Backslash": "backslash", "Semicolon": "semicolon",
		"Quote": "apostrophe", "Comma": "comma", "Period": "period", "Slash": "slash",
		"Backspace": "BackSpace", "Tab": "Tab", "Enter": "Return", "Escape": "Escape", "Space": "space",
		"PageUp": "Prior", "PageDown": "Next", "End": "End", "Home": "Home", "Insert": "Insert",
		"Delete": "Delete", "ArrowLeft": "Left", "ArrowUp": "Up", "ArrowRight": "Right", "ArrowDown": "Down",
	}
	for c := 'A'; c <= 'Z'; c++ {
		m["Key"+string(c)] = strings.ToLower(string(c))
	}
	for c := '0'; c <= '9'; c++ {
		m["Digit"+string(c)] = string(c)
	}
	for i := 1; i <= 24; i++ {
		f := "F" + strconv.Itoa(i)
		m[f] = f
	}
	return m
}()
