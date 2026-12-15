//go:build linux

package wayland

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const layerWriteTimeout = 2 * time.Second

// layerKeys serves Divvy's Vulkan layer (layer/ in the repository), which Path of Exile 2 loads
// once Divvy has installed it. The layer follows the keyboard of the game's own Wayland
// connection, so it sees keys only while the game has focus, on any compositor, and keeps
// Divvy's chords from the game (`hooked 1`) once it has found the game's keyboard. Over an
// abstract Unix socket, Divvy sends `bind id:mods:code ...` (evdev codes) and the layer answers
// `press id` and `release id`.
//
// The layer is also Divvy's passive hook (`input key <evdev> <0|1>` for Esc and Ctrl, `input wheel
// <steps>` while Ctrl is down, up positive) and reports the game's size (`window <width>
// <height> <covers>`, covers meaning it is as large as a monitor).
type layerKeys struct {
	addr string

	mu    sync.Mutex
	line  string
	conns map[*layerConn]struct{}
	input chan platform.InputEvent
	// pressed is the layer that sent the last hotkey press, with the pointer it reported.
	pressed *layerConn
	// onGame hears how each game the layer loaded into draws: as a Wayland or an X11 window.
	onGame func(pid int, wayland bool)
}

type layerConn struct {
	conn net.Conn
	wmu  sync.Mutex
	// covers is the game's last `window` report, and pointer its pointer before the last press
	// (when on the game), both read under layerKeys.mu.
	covers    bool
	pointer   [2]float64
	pointerIn bool
	// wayland: the game said it draws as a Wayland window, where the layer takes its keys.
	wayland bool
}

// layerInputKeys are the keys the layer reports to the passive hook, by evdev code.
var layerInputKeys = map[string]string{"1": "Escape", "29": "ControlLeft", "97": "ControlRight"}

func layerAddr() string { return "@divvy-layer-" + strconv.Itoa(os.Getuid()) }

func newLayerKeys(addr string) *layerKeys {
	return &layerKeys{addr: addr, line: "bind", conns: map[*layerConn]struct{}{}}
}

// connected reports whether a layer takes the keys of a game: one drawing as a Wayland window.
func (k *layerKeys) connected() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for c := range k.conns {
		if c.wayland {
			return true
		}
	}
	return false
}

// coversOutput reports whether a connected game is as large as a monitor, so covering the
// monitor is covering the game.
func (k *layerKeys) coversOutput() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for c := range k.conns {
		if c.covers {
			return true
		}
	}
	return false
}

// Start implements [platform.InputListener] with the events of every connected layer.
func (k *layerKeys) Start(ctx context.Context) (<-chan platform.InputEvent, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.input != nil {
		return nil, platform.ErrAlreadyStarted
	}
	ch := make(chan platform.InputEvent, platform.InputBufferSize)
	k.input = ch
	context.AfterFunc(ctx, func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.input = nil
		close(ch)
	})
	return ch, nil
}

func (k *layerKeys) deliver(ev platform.InputEvent) {
	k.mu.Lock()
	defer k.mu.Unlock()
	select {
	case k.input <- ev:
	default: // no hook running, or a slow one: dropped, as the X11 hook drops them
	}
}

func (k *layerKeys) setCovers(c *layerConn, covers bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	c.covers = covers
}

func (k *layerKeys) setPointer(c *layerConn, arg string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.pressed = c
	c.pointerIn = false
	fields := strings.Fields(arg)
	if len(fields) != 2 {
		return
	}
	x, errX := strconv.Atoi(fields[0])
	y, errY := strconv.Atoi(fields[1])
	if errX == nil && errY == nil {
		c.pointer, c.pointerIn = [2]float64{float64(x), float64(y)}, true
	}
}

// gameCursor is the pointer when the last hotkey was pressed, in logical px from the top left of
// the game's output: known only while the game covers its output, so that its surface and the
// output share an origin.
func (k *layerKeys) gameCursor() (x, y float64, ok bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	c := k.pressed
	if c == nil || !c.pointerIn || !c.covers {
		return 0, 0, false
	}
	return c.pointer[0], c.pointer[1], true
}

// layerHello reads a `hello <pid> <wayland|x11>` line's arguments.
func layerHello(arg string) (pid int, wayland, ok bool) {
	fields := strings.Fields(arg)
	if len(fields) != 2 || (fields[1] != "wayland" && fields[1] != "x11") {
		return 0, false, false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, false, false
	}
	return pid, fields[1] == "wayland", true
}

// WatchLayer installs Divvy's Vulkan layer and, until ctx is done, tells onGame how each game it
// loads into draws. X11 mode uses it to follow a game that runs as a native Wayland window;
// Wayland-native, [Options.OnGame] does the same.
func WatchLayer(ctx context.Context, onGame func(pid int, wayland bool)) {
	watchLayer(ctx, layerAddr(), onGame)
}

func watchLayer(ctx context.Context, addr string, onGame func(pid int, wayland bool)) {
	ensureLayer()
	k := newLayerKeys(addr)
	k.onGame = onGame
	k.run(ctx, func(string) {}, func(string) {})
}

// layerInput turns an `input` line into a passive hook event, reporting whether it is one.
func layerInput(arg string) (platform.InputEvent, bool) {
	fields := strings.Fields(arg)
	switch {
	case len(fields) == 3 && fields[0] == "key":
		key, ok := layerInputKeys[fields[1]]
		if !ok || (fields[2] != "0" && fields[2] != "1") {
			return platform.InputEvent{}, false
		}
		if fields[2] == "1" {
			return platform.InputEvent{Type: platform.KeyDown, Key: key}, true
		}
		return platform.InputEvent{Type: platform.KeyUp, Key: key}, true
	case len(fields) == 2 && fields[0] == "wheel":
		steps, err := strconv.ParseInt(fields[1], 10, 32)
		if err != nil || steps == 0 {
			return platform.InputEvent{}, false
		}
		return platform.InputEvent{Type: platform.Wheel, Delta: int32(steps)}, true
	}
	return platform.InputEvent{}, false
}

func (k *layerKeys) bind(shortcuts []keyBinding) error {
	line := layerBindLine(shortcuts)
	k.mu.Lock()
	k.line = line
	conns := make([]*layerConn, 0, len(k.conns))
	for c := range k.conns {
		conns = append(conns, c)
	}
	k.mu.Unlock()
	for _, c := range conns {
		c.send(line)
	}
	return nil
}

func layerBindLine(shortcuts []keyBinding) string {
	var b strings.Builder
	b.WriteString("bind")
	for _, s := range shortcuts {
		code, ok := evdevCode(s.chord.Key)
		if !ok {
			slog.Warn("vulkan layer: no evdev code for the hotkey", "shortcut", s.id, "chord", s.chord.String())
			continue
		}
		mods := 0
		for _, m := range s.chord.Modifiers {
			switch m {
			case platform.Ctrl:
				mods |= 1
			case platform.Shift:
				mods |= 2
			case platform.Alt:
				mods |= 4
			case platform.Meta:
				mods |= 8
			}
		}
		b.WriteString(" " + s.id + ":" + strconv.Itoa(mods) + ":" + strconv.Itoa(int(code)))
	}
	return b.String()
}

func (k *layerKeys) run(ctx context.Context, press, release func(id string)) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", k.addr)
	if err != nil {
		slog.Warn("vulkan layer: cannot listen", "addr", k.addr, "err", err)
		return
	}
	k.accept(ctx, ln, press, release)
}

func (k *layerKeys) accept(ctx context.Context, ln net.Listener, press, release func(id string)) {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			slog.Warn("vulkan layer: accept", "err", err)
			continue
		}
		if !sameUser(conn) {
			_ = conn.Close()
			continue
		}
		wg.Go(func() { k.serve(ctx, conn, press, release) })
	}
	k.mu.Lock()
	for c := range k.conns {
		_ = c.conn.Close()
	}
	k.mu.Unlock()
}

func sameUser(conn net.Conn) bool {
	// Any user can connect to an abstract socket.
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	_ = raw.Control(func(fd uintptr) {
		cred, err = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	})
	return err == nil && cred != nil && int(cred.Uid) == os.Getuid()
}

func (k *layerKeys) serve(ctx context.Context, conn net.Conn, press, release func(id string)) {
	c := &layerConn{conn: conn}
	// Holding the write lock until the first bind is out keeps a newer one from overtaking it.
	c.wmu.Lock()
	k.mu.Lock()
	k.conns[c] = struct{}{}
	line := k.line
	k.mu.Unlock()
	c.write(line)
	c.wmu.Unlock()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	held := map[string]bool{}
	keysDown := map[string]bool{}
	defer func() {
		stop()
		_ = conn.Close()
		k.mu.Lock()
		delete(k.conns, c)
		if k.pressed == c {
			k.pressed = nil
		}
		k.mu.Unlock()
		// The game quit or crashed with a hotkey, or Ctrl, down.
		for id := range held {
			release(id)
		}
		for key := range keysDown {
			k.deliver(platform.InputEvent{Type: platform.KeyUp, Key: key})
		}
	}()
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		verb, arg, _ := strings.Cut(scanner.Text(), " ")
		switch verb {
		case "hello":
			slog.Info("vulkan layer connected", "game", arg)
			pid, wayland, ok := layerHello(arg)
			if !ok {
				break
			}
			k.mu.Lock()
			c.wayland = wayland
			k.mu.Unlock()
			if k.onGame != nil {
				k.onGame(pid, wayland)
			}
		case "hooked":
			slog.Debug("vulkan layer keeps Divvy's hotkeys from the game", "hooked", arg == "1")
		case "pointer":
			k.setPointer(c, arg)
		case "press":
			held[arg] = true
			press(arg)
		case "release":
			delete(held, arg)
			release(arg)
		case "input":
			if ev, ok := layerInput(arg); ok {
				switch ev.Type {
				case platform.KeyDown:
					keysDown[ev.Key] = true
				case platform.KeyUp:
					delete(keysDown, ev.Key)
				case platform.MouseMove, platform.Wheel:
				}
				k.deliver(ev)
			}
		case "window":
			fields := strings.Fields(arg)
			k.setCovers(c, len(fields) == 3 && fields[2] == "1")
		}
	}
}

func (c *layerConn) send(line string) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.write(line)
}

func (c *layerConn) write(line string) {
	_ = c.conn.SetWriteDeadline(time.Now().Add(layerWriteTimeout))
	if _, err := c.conn.Write([]byte(line + "\n")); err != nil {
		slog.Debug("vulkan layer: send", "err", err)
		_ = c.conn.Close()
	}
}
