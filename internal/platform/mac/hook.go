package mac

import (
	"math"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// The OS-independent half of the passive hook (hook_darwin.go): CGEvent -> [platform.InputEvent]
// translation.

const (
	cgEventMouseMoved         uint32 = 5
	cgEventLeftMouseDragged   uint32 = 6
	cgEventRightMouseDragged  uint32 = 7
	cgEventKeyDown            uint32 = 10
	cgEventKeyUp              uint32 = 11
	cgEventFlagsChanged       uint32 = 12
	cgEventScrollWheel        uint32 = 22
	cgEventOtherMouseDragged  uint32 = 27
	cgEventTapDisabledTimeout uint32 = 0xFFFFFFFE
	cgEventTapDisabledInput   uint32 = 0xFFFFFFFF

	injectedEventMarker int64 = 100
)

func hookEventMask(withMouse bool) uint64 {
	mask := uint64(1)<<cgEventKeyDown | uint64(1)<<cgEventKeyUp | uint64(1)<<cgEventFlagsChanged
	// Mouse moves and the wheel are for Ctrl + wheel stash tab switching.
	if withMouse {
		mask |= uint64(1)<<cgEventMouseMoved | uint64(1)<<cgEventLeftMouseDragged |
			uint64(1)<<cgEventRightMouseDragged | uint64(1)<<cgEventScrollWheel
	}
	return mask
}

type cgEvent struct {
	Type uint32
	// Keycode is kCGKeyboardEventKeycode (key and flags-changed events).
	Keycode int64
	// Flags is CGEventGetFlags (flags-changed events).
	Flags uint64
	// X, Y is CGEventGetLocation (mouse moves).
	X, Y float64
	// WheelY is kCGScrollWheelEventPointDeltaAxis1 (scroll events).
	WheelY int64
	// SourceUser is kCGEventSourceUserData.
	SourceUser int64
}

type hookState struct {
	// lastFlags decides whether a flags-changed event is a modifier press or release.
	lastFlags uint64
}

func (s *hookState) mapEvent(ev cgEvent) (platform.InputEvent, bool) {
	// The hook follows the user's input. Divvy's own chord would end a Ctrl the user holds without
	// macOS seeing it as held, such as one posted by another app.
	if ev.SourceUser == injectedEventMarker {
		return platform.InputEvent{}, false
	}
	// Mouse buttons and horizontal-only scrolls are dropped.
	switch ev.Type {
	case cgEventKeyDown, cgEventKeyUp:
		code, ok := keycodeOf(ev.Keycode)
		if !ok {
			return platform.InputEvent{}, false
		}
		typ := platform.KeyDown
		if ev.Type == cgEventKeyUp {
			typ = platform.KeyUp
		}
		return platform.InputEvent{Type: typ, Key: keyName(code)}, true
	case cgEventFlagsChanged:
		code, ok := keycodeOf(ev.Keycode)
		if !ok {
			return platform.InputEvent{}, false
		}
		// Fewer flags than before means a modifier went up.
		typ := platform.KeyDown
		if ev.Flags < s.lastFlags {
			typ = platform.KeyUp
		}
		s.lastFlags = ev.Flags
		return platform.InputEvent{Type: typ, Key: keyName(code)}, true
	case cgEventMouseMoved, cgEventLeftMouseDragged, cgEventRightMouseDragged, cgEventOtherMouseDragged:
		// Drags move the pointer too.
		return platform.InputEvent{Type: platform.MouseMove, X: saturateI32(ev.X), Y: saturateI32(ev.Y)}, true
	case cgEventScrollWheel:
		if ev.WheelY == 0 {
			return platform.InputEvent{}, false
		}
		return platform.InputEvent{Type: platform.Wheel, Delta: int32(min(max(ev.WheelY, math.MinInt32), math.MaxInt32))}, true
	}
	return platform.InputEvent{}, false
}

func keycodeOf(v int64) (uint16, bool) {
	if v < 0 || v > math.MaxUint16 {
		return 0, false
	}
	return uint16(v), true
}

func saturateI32(v float64) int32 {
	if math.IsNaN(v) {
		return 0
	}
	return int32(min(max(math.Trunc(v), math.MinInt32), math.MaxInt32))
}
