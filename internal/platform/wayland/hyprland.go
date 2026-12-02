//go:build linux

package wayland

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const hyprlandTimeout = 2 * time.Second

// hyprlandKeys binds Divvy's portal shortcuts to their keys through Hyprland's IPC: Hyprland's
// portal ignores the keys an app suggests, and only a bind with the `global` dispatcher fires a
// shortcut. Hyprland 0.57 and later configure through Lua, so the binds are Lua run with `eval`.
type hyprlandKeys struct {
	dir   string // $XDG_RUNTIME_DIR/hypr/$HYPRLAND_INSTANCE_SIGNATURE
	appID string

	mu sync.Mutex
	// Bound is what is bound now (key combinations); want what should be.
	bound []string
	want  []keyBinding
}

func newHyprlandKeys(dir, appID string) *hyprlandKeys {
	return &hyprlandKeys{dir: dir, appID: appID}
}

func (*hyprlandKeys) viaPortal() bool { return true }

func (h *hyprlandKeys) bind(shortcuts []keyBinding) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.want = slices.Clone(shortcuts)
	return h.apply()
}

func (h *hyprlandKeys) apply() error {
	// Called with h.mu held. A combination is unbound before it is bound, so a matching bind in
	// the user's config (or one left by an earlier run) does not fire the shortcut twice.
	var lua []string
	for _, combo := range h.bound {
		lua = append(lua, "hl.unbind("+strconv.Quote(combo)+")")
	}
	bound := make([]string, 0, len(h.want))
	for _, b := range h.want {
		combo, ok := hyprlandCombo(b.chord)
		if !ok {
			continue
		}
		bound = append(bound, combo)
		lua = append(lua,
			"hl.unbind("+strconv.Quote(combo)+")",
			fmt.Sprintf("hl.bind(%s, hl.dsp.global(%s))",
				strconv.Quote(combo), strconv.Quote(h.appID+":"+b.id)))
	}
	if len(lua) == 0 {
		return nil
	}
	if err := h.eval(strings.Join(lua, "; ")); err != nil {
		return err
	}
	h.bound = bound
	return nil
}

func (h *hyprlandKeys) eval(lua string) error {
	reply, err := h.request("eval " + lua)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reply) != "ok" {
		return platform.Backend("hyprland: %s", strings.TrimSpace(reply))
	}
	return nil
}

func (h *hyprlandKeys) request(cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hyprlandTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(h.dir, ".socket.sock"))
	if err != nil {
		return "", platform.Backend("hyprland: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(hyprlandTimeout))
	if _, err := io.WriteString(conn, cmd); err != nil {
		return "", platform.Backend("hyprland: %w", err)
	}
	reply, err := io.ReadAll(conn)
	if err != nil {
		return "", platform.Backend("hyprland: %w", err)
	}
	return string(reply), nil
}

func (h *hyprlandKeys) run(ctx context.Context, _, _ func(string)) {
	defer h.removeAll()
	for ctx.Err() == nil {
		h.follow(ctx)
		// Hyprland restarted or the socket broke: try again shortly.
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// follow re-applies the binds whenever Hyprland reloads its config, which drops binds made at
// runtime, until the event socket closes or ctx is done.
func (h *hyprlandKeys) follow(ctx context.Context) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(h.dir, ".socket2.sock"))
	if err != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	lines := bufio.NewScanner(conn)
	for lines.Scan() {
		if !strings.HasPrefix(lines.Text(), "configreloaded>>") {
			continue
		}
		h.mu.Lock()
		h.bound = nil // the reload dropped them
		err := h.apply()
		h.mu.Unlock()
		if err != nil {
			slog.Warn("hyprland: rebinding the hotkeys after a config reload failed", "err", err)
		}
	}
}

func (h *hyprlandKeys) removeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.want = nil
	if err := h.apply(); err != nil {
		slog.Debug("hyprland: removing the hotkey binds", "err", err)
	}
}

func hyprlandCombo(c platform.Chord) (string, bool) {
	// Hyprland's key syntax: modifiers, then the key's XKB keysym name, joined with " + ".
	key, ok := keysymNames[c.Key]
	if !ok {
		return "", false
	}
	var parts []string
	for _, m := range []struct {
		mod  platform.KeyModifier
		name string
	}{{platform.Ctrl, "CTRL"}, {platform.Alt, "ALT"}, {platform.Shift, "SHIFT"}, {platform.Meta, "SUPER"}} {
		if slices.Contains(c.Modifiers, m.mod) {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, key), " + "), true
}
