//go:build linux

package wayland

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// wayfireKeys binds Divvy's hotkeys through Wayfire's IPC (its `ipc` and `command` plugins),
// which has no GlobalShortcuts portal. Each key is registered twice, without a command: Wayfire
// then sends a `command-binding` event to the connection that registered it, once on press and
// once, for the `release` binding, on release. The bindings belong to that connection: they
// survive config reloads and go when it closes.
type wayfireKeys struct {
	socket string // $WAYFIRE_SOCKET

	mu      sync.Mutex
	conn    net.Conn
	want    []keyBinding
	replies chan wayfireMessage
	// The reader goroutine takes idMu, never mu: mu is held while waiting for its replies.
	idMu sync.Mutex
	// Binding ids by the shortcut each fires, and whether on release.
	ids map[uint64]wayfireBinding
}

type wayfireBinding struct {
	shortcut string
	release  bool
}

type wayfireMessage struct {
	Result    string `json:"result"`
	Error     string `json:"error"`
	Event     string `json:"event"`
	BindingID uint64 `json:"binding-id"`
}

func newWayfireKeys(socket string) *wayfireKeys {
	return &wayfireKeys{socket: socket, replies: make(chan wayfireMessage, 1)}
}

func (*wayfireKeys) viaPortal() bool { return false }

func (k *wayfireKeys) bind(shortcuts []keyBinding) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.want = slices.Clone(shortcuts)
	if k.conn == nil {
		return nil // run connects, then registers them
	}
	return k.apply()
}

func (k *wayfireKeys) apply() error {
	// Called with k.mu held, on a connection run reads the replies of. Only Divvy's own
	// bindings are unregistered: command/clear-bindings removes other clients' instead.
	k.idMu.Lock()
	old := k.ids
	k.ids = map[uint64]wayfireBinding{}
	k.idMu.Unlock()
	for id := range old {
		if err := k.call("command/unregister-binding", map[string]any{"binding-id": id}, nil); err != nil {
			return err
		}
	}
	for _, b := range k.want {
		combo, ok := wayfireCombo(b.chord)
		if !ok {
			continue
		}
		for _, release := range []bool{false, true} {
			data := map[string]any{"binding": combo}
			if release {
				data["mode"] = "release"
			}
			var id uint64
			if err := k.call("command/register-binding", data, &id); err != nil {
				return err
			}
			k.idMu.Lock()
			k.ids[id] = wayfireBinding{shortcut: b.id, release: release}
			k.idMu.Unlock()
		}
	}
	return nil
}

func (k *wayfireKeys) call(method string, data map[string]any, id *uint64) error {
	msg, err := json.Marshal(map[string]any{"method": method, "data": data})
	if err != nil {
		return err
	}
	_ = k.conn.SetWriteDeadline(time.Now().Add(swayTimeout))
	if err := wayfireWrite(k.conn, msg); err != nil {
		return err
	}
	select {
	case reply := <-k.replies:
		if reply.Error != "" {
			return platform.Backend("wayfire: %s: %s", method, reply.Error)
		}
		if id != nil {
			*id = reply.BindingID
		}
		return nil
	case <-time.After(swayTimeout):
		return platform.Backend("wayfire: no answer to %s", method)
	}
}

func (k *wayfireKeys) run(ctx context.Context, press, release func(string)) {
	for ctx.Err() == nil {
		k.follow(ctx, press, release)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (k *wayfireKeys) follow(ctx context.Context, press, release func(string)) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", k.socket)
	if err != nil {
		return
	}
	defer conn.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			msg, err := wayfireRead(conn)
			if err != nil {
				return
			}
			var m wayfireMessage
			if json.Unmarshal(msg, &m) != nil {
				continue
			}
			if m.Event != "command-binding" {
				select {
				case k.replies <- m:
				default:
				}
				continue
			}
			k.idMu.Lock()
			b, ok := k.ids[m.BindingID]
			k.idMu.Unlock()
			switch {
			case !ok:
			case b.release:
				release(b.shortcut)
			default:
				press(b.shortcut)
			}
		}
	}()
	k.mu.Lock()
	k.conn = conn
	if err := k.apply(); err != nil {
		slog.Warn("wayfire: binding the hotkeys failed", "err", err)
	}
	k.mu.Unlock()
	select {
	case <-ctx.Done():
		k.mu.Lock()
		k.want = nil
		if err := k.apply(); err != nil {
			slog.Debug("wayfire: removing the hotkey bindings", "err", err)
		}
		k.conn = nil
		k.mu.Unlock()
	case <-done:
		k.mu.Lock()
		k.conn = nil
		k.mu.Unlock()
		k.idMu.Lock()
		k.ids = nil // they went with the connection
		k.idMu.Unlock()
	}
}

func wayfireWrite(w io.Writer, msg []byte) error {
	head := make([]byte, 4)
	binary.LittleEndian.PutUint32(head, uint32(len(msg)))
	if _, err := w.Write(append(head, msg...)); err != nil {
		return platform.Backend("wayfire: %w", err)
	}
	return nil
}

func wayfireRead(r io.Reader) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.LittleEndian.Uint32(head))
	if _, err := io.ReadFull(r, msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func wayfireCombo(c platform.Chord) (string, bool) {
	// Wayfire's key syntax: <modifier>s, then the key's evdev name.
	key, ok := evdevNames[c.Key]
	if !ok {
		return "", false
	}
	var parts []string
	for _, m := range []struct {
		mod  platform.KeyModifier
		name string
	}{{platform.Ctrl, "<ctrl>"}, {platform.Alt, "<alt>"}, {platform.Shift, "<shift>"}, {platform.Meta, "<super>"}} {
		if slices.Contains(c.Modifiers, m.mod) {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, key), " "), true
}

var evdevNames = func() map[string]string {
	m := map[string]string{
		"Backquote": "KEY_GRAVE", "Minus": "KEY_MINUS", "Equal": "KEY_EQUAL", "BracketLeft": "KEY_LEFTBRACE",
		"BracketRight": "KEY_RIGHTBRACE", "Backslash": "KEY_BACKSLASH", "Semicolon": "KEY_SEMICOLON",
		"Quote": "KEY_APOSTROPHE", "Comma": "KEY_COMMA", "Period": "KEY_DOT", "Slash": "KEY_SLASH",
		"Backspace": "KEY_BACKSPACE", "Tab": "KEY_TAB", "Enter": "KEY_ENTER", "Escape": "KEY_ESC", "Space": "KEY_SPACE",
		"PageUp": "KEY_PAGEUP", "PageDown": "KEY_PAGEDOWN", "End": "KEY_END", "Home": "KEY_HOME", "Insert": "KEY_INSERT",
		"Delete": "KEY_DELETE", "ArrowLeft": "KEY_LEFT", "ArrowUp": "KEY_UP", "ArrowRight": "KEY_RIGHT", "ArrowDown": "KEY_DOWN",
	}
	for c := 'A'; c <= 'Z'; c++ {
		m["Key"+string(c)] = "KEY_" + string(c)
	}
	for c := '0'; c <= '9'; c++ {
		m["Digit"+string(c)] = "KEY_" + string(c)
	}
	for i := 1; i <= 24; i++ {
		f := "F" + strconv.Itoa(i)
		m[f] = "KEY_" + f
	}
	return m
}()
