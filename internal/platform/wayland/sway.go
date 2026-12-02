//go:build linux

package wayland

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// sway's IPC (i3's): "i3-ipc", a payload length and a message type (native byte order), then the
// payload.
const (
	swayMagic          = "i3-ipc"
	swayRunCommand     = 0
	swaySubscribe      = 2
	swayEventWorkspace = 0x80000000
	swayEventBinding   = 0x80000005
	swayTimeout        = 2 * time.Second
)

// swayKeys binds Divvy's hotkeys with `bindsym` over sway's IPC, which has no GlobalShortcuts
// portal: each key runs `nop <app id>:<shortcut id>` when pressed, and again with `:release`
// when released, and sway reports both as binding events.
type swayKeys struct {
	socket string // $SWAYSOCK
	appID  string

	mu    sync.Mutex
	bound []string // key combinations
	want  []keyBinding
}

func newSwayKeys(socket, appID string) *swayKeys { return &swayKeys{socket: socket, appID: appID} }

func (*swayKeys) viaPortal() bool { return false }

func (k *swayKeys) bind(shortcuts []keyBinding) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.want = slices.Clone(shortcuts)
	return k.apply()
}

func (k *swayKeys) apply() error {
	// Called with k.mu held.
	var cmds []string
	for _, combo := range k.bound {
		cmds = append(cmds, "unbindsym "+combo, "unbindsym --release "+combo)
	}
	bound := make([]string, 0, len(k.want))
	for _, b := range k.want {
		combo, ok := swayCombo(b.chord)
		if !ok {
			continue
		}
		bound = append(bound, combo)
		cmds = append(cmds,
			fmt.Sprintf("bindsym --no-repeat %s nop %s:%s", combo, k.appID, b.id),
			fmt.Sprintf("bindsym --release %s nop %s:%s:release", combo, k.appID, b.id))
	}
	if len(cmds) == 0 {
		return nil
	}
	if err := k.run1(strings.Join(cmds, "; ")); err != nil {
		return err
	}
	k.bound = bound
	return nil
}

// run1 runs sway commands on a connection of their own.
func (k *swayKeys) run1(cmd string) error {
	ctx, cancel := context.WithTimeout(context.Background(), swayTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", k.socket)
	if err != nil {
		return platform.Backend("sway: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(swayTimeout))
	if err := swayWrite(conn, swayRunCommand, []byte(cmd)); err != nil {
		return err
	}
	_, payload, err := swayRead(conn)
	if err != nil {
		return err
	}
	var results []struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(payload, &results); err != nil {
		return platform.Backend("sway: %w", err)
	}
	for _, r := range results {
		if !r.Success {
			return platform.Backend("sway: %s", r.Error)
		}
	}
	return nil
}

func (k *swayKeys) run(ctx context.Context, press, release func(string)) {
	defer k.removeAll()
	for ctx.Err() == nil {
		k.follow(ctx, press, release)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// follow reports the bindings' presses and releases, and binds again after `reload` (which
// drops bindings made at runtime), until the connection closes or ctx is done.
func (k *swayKeys) follow(ctx context.Context, press, release func(string)) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", k.socket)
	if err != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	if err := swayWrite(conn, swaySubscribe, []byte(`["binding","workspace"]`)); err != nil {
		return
	}
	prefix := "nop " + k.appID + ":"
	for {
		kind, payload, err := swayRead(conn)
		if err != nil {
			return
		}
		switch kind {
		case swayEventBinding:
			var ev struct {
				Binding struct {
					Command string `json:"command"`
				} `json:"binding"`
			}
			if json.Unmarshal(payload, &ev) != nil || !strings.HasPrefix(ev.Binding.Command, prefix) {
				continue
			}
			id := strings.TrimPrefix(ev.Binding.Command, prefix)
			if id, ok := strings.CutSuffix(id, ":release"); ok {
				release(id)
			} else {
				press(id)
			}
		case swayEventWorkspace:
			var ev struct {
				Change string `json:"change"`
			}
			if json.Unmarshal(payload, &ev) != nil || ev.Change != "reload" {
				continue
			}
			k.mu.Lock()
			k.bound = nil // the reload dropped them
			err := k.apply()
			k.mu.Unlock()
			if err != nil {
				slog.Warn("sway: rebinding the hotkeys after a reload failed", "err", err)
			}
		}
	}
}

func (k *swayKeys) removeAll() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.want = nil
	if err := k.apply(); err != nil {
		slog.Debug("sway: removing the hotkey bindings", "err", err)
	}
}

func swayWrite(w io.Writer, kind uint32, payload []byte) error {
	head := make([]byte, len(swayMagic)+8)
	copy(head, swayMagic)
	binary.NativeEndian.PutUint32(head[len(swayMagic):], uint32(len(payload)))
	binary.NativeEndian.PutUint32(head[len(swayMagic)+4:], kind)
	if _, err := w.Write(append(head, payload...)); err != nil {
		return platform.Backend("sway: %w", err)
	}
	return nil
}

func swayRead(r io.Reader) (uint32, []byte, error) {
	head := make([]byte, len(swayMagic)+8)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, nil, platform.Backend("sway: %w", err)
	}
	if string(head[:len(swayMagic)]) != swayMagic {
		return 0, nil, platform.Backend("sway: not an IPC reply")
	}
	payload := make([]byte, binary.NativeEndian.Uint32(head[len(swayMagic):]))
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, platform.Backend("sway: %w", err)
	}
	return binary.NativeEndian.Uint32(head[len(swayMagic)+4:]), payload, nil
}

func swayCombo(c platform.Chord) (string, bool) {
	// sway's key syntax: modifiers, then the key's XKB keysym name, joined with +.
	key, ok := keysymNames[c.Key]
	if !ok {
		return "", false
	}
	var parts []string
	for _, m := range []struct {
		mod  platform.KeyModifier
		name string
	}{{platform.Ctrl, "Ctrl"}, {platform.Alt, "Mod1"}, {platform.Shift, "Shift"}, {platform.Meta, "Mod4"}} {
		if slices.Contains(c.Modifiers, m.mod) {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, key), "+"), true
}
