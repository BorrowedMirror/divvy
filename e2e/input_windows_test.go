//go:build e2e

package e2e

import (
	"fmt"
	"testing"

	"golang.org/x/sys/windows"
)

var keybdEvent, mouseEvent = windows.NewLazySystemDLL("user32.dll").NewProc("keybd_event"),
	windows.NewLazySystemDLL("user32.dll").NewProc("mouse_event")

const (
	vkControl = 0x11
	vkMenu    = 0x12
	vkD       = 'D'

	keyeventfKeyUp   = 0x0002
	mouseeventfWheel = 0x0800
	wheelDelta       = 120
)

// pressHotkey presses the default item summary hotkey, Ctrl+D or (pinned) Ctrl+Alt+D.
func pressHotkey(pinned bool) error {
	keys := []uintptr{vkControl}
	if pinned {
		keys = append(keys, vkMenu)
	}
	keys = append(keys, vkD)
	if err := keybdEvent.Find(); err != nil {
		return fmt.Errorf("keybd_event: %w", err)
	}
	for _, vk := range keys {
		keybdEvent.Call(vk, 0, 0, 0)
	}
	for i := range keys {
		keybdEvent.Call(keys[len(keys)-1-i], 0, keyeventfKeyUp, 0)
	}
	return nil
}

// ctrlWheel puts Ctrl down until the test ends and returns turn, which turns the wheel one notch.
func ctrlWheel(t *testing.T) (turn func(up bool)) {
	t.Helper()
	t.Cleanup(func() { keybdEvent.Call(vkControl, 0, keyeventfKeyUp, 0) })
	keybdEvent.Call(vkControl, 0, 0, 0)
	return func(up bool) {
		delta := int32(wheelDelta)
		if !up {
			delta = -delta
		}
		mouseEvent.Call(mouseeventfWheel, 0, 0, uintptr(uint32(delta)), 0)
	}
}

func gameIsFrontApp(_ *testing.T, app *appProcess, _ *gameProcess) bool {
	s, err := app.State()
	return err == nil && s.CanCopy
}
