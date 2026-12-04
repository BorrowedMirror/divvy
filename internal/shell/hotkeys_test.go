package shell

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

type fakeShortcuts struct {
	callbacks     map[string]func()
	registerErr   map[string]error
	unregisterErr map[string]error
	registered    []string
	unregistered  []string
	// sessionTypes is XDG_SESSION_TYPE as each Register call saw it.
	sessionTypes []string
}

func newFakeShortcuts() *fakeShortcuts {
	return &fakeShortcuts{callbacks: map[string]func(){}, registerErr: map[string]error{}, unregisterErr: map[string]error{}}
}

func (f *fakeShortcuts) Register(accel string, callback func()) error {
	v, ok := os.LookupEnv("XDG_SESSION_TYPE")
	if !ok {
		v = "<unset>"
	}
	f.sessionTypes = append(f.sessionTypes, v)
	if err := f.registerErr[accel]; err != nil {
		return err
	}
	f.registered = append(f.registered, accel)
	f.callbacks[accel] = callback
	return nil
}

func (f *fakeShortcuts) Unregister(accel string) error {
	f.unregistered = append(f.unregistered, accel)
	delete(f.callbacks, accel)
	return f.unregisterErr[accel]
}

func newTestHotkeys(x11 bool) (*Hotkeys, *fakeShortcuts) {
	f := newFakeShortcuts()
	h := NewHotkeys(newTestApp(), x11)
	h.shortcuts = f
	return h, f
}

var (
	priceCheck = platform.Action(platform.PriceCheck)
	openTrade  = platform.Action(platform.OpenTrade)
	ctrlD      = platform.NewChord("KeyD", platform.Ctrl)
	ctrlE      = platform.NewChord("KeyE", platform.Ctrl)
)

func TestHotkeysRegisterBindsTheAccelerator(t *testing.T) {
	h, f := newTestHotkeys(false)

	require.NoError(t, h.Register(priceCheck, ctrlD))
	assert.Equal(t, []string{"Ctrl+D"}, f.registered)

	require.NoError(t, h.Register(priceCheck, ctrlD), "the same chord again is a no-op")
	assert.Equal(t, []string{"Ctrl+D"}, f.registered)
	assert.Empty(t, f.unregistered)

	require.NoError(t, h.Register(priceCheck, ctrlE))
	assert.Equal(t, []string{"Ctrl+D"}, f.unregistered)
	assert.Equal(t, []string{"Ctrl+D", "Ctrl+E"}, f.registered)
}

func TestHotkeysRegisterRejectsAChordAnotherActionHolds(t *testing.T) {
	h, f := newTestHotkeys(false)
	require.NoError(t, h.Register(priceCheck, ctrlD))

	err := h.Register(openTrade, ctrlD)
	require.ErrorIs(t, err, platform.ErrHotkeyConflict)
	assert.Contains(t, err.Error(), "Ctrl+D")
	assert.Equal(t, []string{"Ctrl+D"}, f.registered)
}

func TestHotkeysRegisterRejectsAnInvalidChord(t *testing.T) {
	h, f := newTestHotkeys(false)

	err := h.Register(priceCheck, platform.NewChord("Numpad5"))
	require.ErrorIs(t, err, platform.ErrInvalidChord)
	assert.Empty(t, f.registered)
}

func TestHotkeysRegisterMapsWailsErrors(t *testing.T) {
	h, f := newTestHotkeys(false)
	f.registerErr["Ctrl+D"] = errors.New("the shortcut is already registered (possibly by another application)")
	f.registerErr["Ctrl+E"] = errors.New("X11 grab failed")

	err := h.Register(priceCheck, ctrlD)
	require.ErrorIs(t, err, platform.ErrHotkeyConflict)

	err = h.Register(priceCheck, ctrlE)
	require.ErrorIs(t, err, platform.ErrInvalidChord)
	assert.Contains(t, err.Error(), "X11 grab failed")

	require.NoError(t, h.Unregister(priceCheck), "a failed registration binds nothing")
	assert.Empty(t, f.unregistered)
}

func TestHotkeysFireEventsAndDropPressesWhenTheConsumerIsStuck(t *testing.T) {
	h, f := newTestHotkeys(false)
	require.NoError(t, h.Register(priceCheck, ctrlD))
	require.NoError(t, h.Register(openTrade, ctrlE))

	events, err := h.Events()
	require.NoError(t, err)
	_, err = h.Events()
	require.ErrorIs(t, err, platform.ErrAlreadyStarted)

	f.callbacks["Ctrl+E"]()
	assert.Equal(t, platform.HotkeyEvent{Action: openTrade}, <-events)

	for range cap(h.events) + 10 {
		f.callbacks["Ctrl+D"]()
	}
	assert.Len(t, events, cap(h.events))
	assert.Equal(t, platform.HotkeyEvent{Action: priceCheck}, <-events)
}

func TestHotkeysX11ForcesTheSessionTypeForTheFirstRegistrationOnly(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	h, f := newTestHotkeys(true)

	require.NoError(t, h.Register(priceCheck, ctrlD))
	require.NoError(t, h.Register(openTrade, ctrlE))

	assert.Equal(t, []string{"x11", "wayland"}, f.sessionTypes)
	assert.Equal(t, "wayland", os.Getenv("XDG_SESSION_TYPE"))
}

func TestHotkeysX11RestoresAnUnsetSessionType(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "")
	require.NoError(t, os.Unsetenv("XDG_SESSION_TYPE"))
	h, f := newTestHotkeys(true)
	f.registerErr["Ctrl+D"] = errors.New("boom")

	require.ErrorIs(t, h.Register(priceCheck, ctrlD), platform.ErrInvalidChord, "the first call's error is returned")

	assert.Equal(t, []string{"x11"}, f.sessionTypes)
	_, set := os.LookupEnv("XDG_SESSION_TYPE")
	assert.False(t, set)
}

func TestHotkeysWithoutX11LeaveTheSessionTypeAlone(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	h, f := newTestHotkeys(false)

	require.NoError(t, h.Register(priceCheck, ctrlD))
	assert.Equal(t, []string{"wayland"}, f.sessionTypes)
}

func TestHotkeysUnregister(t *testing.T) {
	h, f := newTestHotkeys(false)
	require.NoError(t, h.Unregister(priceCheck), "an unbound action is a no-op")
	assert.Empty(t, f.unregistered)

	require.NoError(t, h.Register(priceCheck, ctrlD))
	f.unregisterErr["Ctrl+D"] = errors.New("not grabbed")
	require.EqualError(t, h.Unregister(priceCheck), "not grabbed")
	assert.Equal(t, []string{"Ctrl+D"}, f.unregistered)

	require.NoError(t, h.Register(openTrade, ctrlD), "the chord is free again")
}

func TestHotkeysUnregisterAll(t *testing.T) {
	h, f := newTestHotkeys(false)
	require.NoError(t, h.RegisterAll([]platform.Binding{{Action: priceCheck, Chord: ctrlD}, {Action: openTrade, Chord: ctrlE}}))
	f.unregisterErr["Ctrl+E"] = errors.New("not grabbed")

	err := h.UnregisterAll()
	require.ErrorIs(t, err, platform.ErrBackend)
	assert.Contains(t, err.Error(), "unregister Ctrl+E: not grabbed")
	assert.ElementsMatch(t, []string{"Ctrl+D", "Ctrl+E"}, f.unregistered)

	require.NoError(t, h.UnregisterAll())
	assert.Len(t, f.unregistered, 2, "nothing is left bound")
}

func TestHotkeysRegisterAllStopsAtTheFirstError(t *testing.T) {
	h, f := newTestHotkeys(false)
	err := h.RegisterAll([]platform.Binding{
		{Action: priceCheck, Chord: platform.NewChord("Numpad5")},
		{Action: openTrade, Chord: ctrlE},
	})
	require.ErrorIs(t, err, platform.ErrInvalidChord)
	assert.Empty(t, f.registered)
	assert.Nil(t, h.Notes())
}

func TestSetEnvRestores(t *testing.T) {
	t.Setenv("DIVVY_SHELL_TEST", "before")
	restore := setEnv("DIVVY_SHELL_TEST", "during")
	assert.Equal(t, "during", os.Getenv("DIVVY_SHELL_TEST"))
	restore()
	assert.Equal(t, "before", os.Getenv("DIVVY_SHELL_TEST"))

	require.NoError(t, os.Unsetenv("DIVVY_SHELL_TEST"))
	restore = setEnv("DIVVY_SHELL_TEST", "during")
	assert.Equal(t, "during", os.Getenv("DIVVY_SHELL_TEST"))
	restore()
	_, set := os.LookupEnv("DIVVY_SHELL_TEST")
	assert.False(t, set)
}
