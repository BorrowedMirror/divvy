package x11

// Physical key state on X11 (QueryKeymap + GetModifierMapping).
//
// Used before synthesising the copy chord:
//   - A global hotkey triggers on an XGrabKey passive grab, which turns into an active keyboard
//     grab for as long as the hotkey's key is held. While that grab is active every key event,
//     including our XTEST Ctrl+C, is delivered to the grabbing client (us), not the game. So we
//     first wait (capped) until no non-modifier key is down.
//   - Modifiers still held (Ctrl from Ctrl+D) feed [platform.PlanChord].

import (
	"slices"
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// keymap is a QueryKeymap bit vector: bit k set = keycode k is down.
type keymap [32]byte

const releasePoll = 5 * time.Millisecond

func isDown(keys *keymap, keycode uint8) bool {
	return keys[keycode/8]&(1<<(keycode%8)) != 0
}

// The server's modifier mapping: eight rows (Shift, Lock, Control, Mod1..Mod5)
// of keycodes.
type modifierMap struct {
	rows [8][]uint8
}

func modifierRow(m platform.KeyModifier) int {
	// Mod1 = Alt, Mod4 = Super: the near-universal XKB defaults.
	switch m {
	case platform.Shift:
		return 0
	case platform.Ctrl:
		return 2
	case platform.Alt:
		return 3
	default: // Meta
		return 6
	}
}

var allModifiers = [...]platform.KeyModifier{platform.Ctrl, platform.Alt, platform.Shift, platform.Meta}

func modifierMapFromReply(keycodes []uint8) modifierMap {
	var m modifierMap
	// A GetModifierMapping reply: len(keycodes) == 8 * keycodes_per_modifier; 0 = unused.
	per := len(keycodes) / 8
	if per == 0 {
		return m
	}
	for i := range m.rows {
		var row []uint8
		for _, k := range keycodes[i*per : (i+1)*per] {
			if k != 0 {
				row = append(row, k)
			}
		}
		m.rows[i] = row
	}
	return m
}

func (m *modifierMap) isModifier(keycode uint8) bool {
	// Any modifier counts, incl. Lock, NumLock, ISO_Level3...
	for _, r := range m.rows {
		if slices.Contains(r, keycode) {
			return true
		}
	}
	return false
}

func (m *modifierMap) heldKeycodes(mod platform.KeyModifier, keys *keymap) []uint8 {
	var out []uint8
	for _, k := range m.rows[modifierRow(mod)] {
		if isDown(keys, k) {
			out = append(out, k)
		}
	}
	return out
}

func (m *modifierMap) held(keys *keymap) []platform.KeyModifier {
	var out []platform.KeyModifier
	for _, mod := range allModifiers {
		if len(m.heldKeycodes(mod, keys)) > 0 {
			out = append(out, mod)
		}
	}
	return out
}

func (m *modifierMap) nonModifierDown(keys *keymap) bool {
	return len(m.nonModifiersDown(keys)) > 0
}

func (m *modifierMap) nonModifiersDown(keys *keymap) []uint8 {
	var down []uint8
	for k := range 248 {
		if kc := uint8(k + 8); isDown(keys, kc) && !m.isModifier(kc) {
			down = append(down, kc)
		}
	}
	return down
}

func waitForRelease(m *modifierMap, limit time.Duration, query func() (keymap, bool)) (keymap, bool) {
	start := time.Now()
	for {
		keys, ok := query()
		if !ok {
			return keymap{}, false
		}
		if !m.nonModifierDown(&keys) || time.Since(start) >= limit {
			return keys, true
		}
		time.Sleep(releasePoll)
	}
}

type heldState struct {
	modifiers []platform.KeyModifier
	// Per modifier in modifiers, so the exact key (e.g. Shift_R) is released.
	keycodes map[platform.KeyModifier][]uint8
}

func heldStateFromKeymap(m *modifierMap, keys *keymap) heldState {
	h := heldState{modifiers: m.held(keys), keycodes: map[platform.KeyModifier][]uint8{}}
	for _, mod := range h.modifiers {
		h.keycodes[mod] = m.heldKeycodes(mod, keys)
	}
	return h
}

func (h *heldState) keycodesOf(m platform.KeyModifier) []uint8 {
	return h.keycodes[m]
}
