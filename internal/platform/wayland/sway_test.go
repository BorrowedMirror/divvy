//go:build linux

package wayland

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// fakeSway serves sway's IPC on socket: each RUN_COMMAND is recorded and answered with reply
// (a JSON result list), and each SUBSCRIBE connection is handed to the test to send events on.
func fakeSway(t *testing.T, reply string) (socket string, commands <-chan string, subscribers <-chan net.Conn) {
	t.Helper()
	socket = filepath.Join(t.TempDir(), "sway-ipc.sock")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	cmds := make(chan string, 16)
	subs := make(chan net.Conn, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			kind, payload, err := swayRead(c)
			if err != nil {
				c.Close()
				continue
			}
			switch kind {
			case swayRunCommand:
				cmds <- string(payload)
				_ = swayWrite(c, swayRunCommand, []byte(reply))
				c.Close()
			case swaySubscribe:
				assert.JSONEq(t, `["binding","workspace"]`, string(payload))
				_ = swayWrite(c, swaySubscribe, []byte(`{"success":true}`))
				subs <- c
			}
		}
	}()
	return socket, cmds, subs
}

func swayEvent(t *testing.T, c net.Conn, kind uint32, payload string) {
	t.Helper()
	require.NoError(t, swayWrite(c, kind, []byte(payload)))
}

func TestSwayBindsPressAndReleaseAndRebindsAfterAReload(t *testing.T) {
	socket, commands, subscribers := fakeSway(t, `[{"success":true},{"success":true}]`)
	k := newSwayKeys(socket, "app.divvy")
	assert.False(t, k.viaPortal())

	require.NoError(t, k.bind([]keyBinding{
		{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)},
		{id: "numpad", chord: platform.NewChord("Numpad1")},
	}))
	assert.Equal(t, "bindsym --no-repeat Ctrl+d nop app.divvy:price-check; bindsym --release Ctrl+d nop app.divvy:price-check:release", next(t, commands))

	// A changed hotkey: the old key is unbound first.
	require.NoError(t, k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Alt, platform.Shift, platform.Meta)}}))
	assert.Equal(t, "unbindsym Ctrl+d; unbindsym --release Ctrl+d; "+
		"bindsym --no-repeat Mod1+Shift+Mod4+d nop app.divvy:price-check; bindsym --release Mod1+Shift+Mod4+d nop app.divvy:price-check:release", next(t, commands))

	pressed, released := make(chan string, 4), make(chan string, 4)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, func(id string) { pressed <- id }, func(id string) { released <- id })
		close(done)
	}()
	sub := recv(t, subscribers, "an event subscription")

	swayEvent(t, sub, swayEventBinding, `{"binding":{"command":"nop other.app:price-check"}}`)
	swayEvent(t, sub, swayEventBinding, `not json`)
	swayEvent(t, sub, swayEventBinding, `{"binding":{"command":"nop app.divvy:price-check"}}`)
	assert.Equal(t, "price-check", next(t, pressed))
	swayEvent(t, sub, swayEventBinding, `{"binding":{"command":"nop app.divvy:price-check:release"}}`)
	assert.Equal(t, "price-check", next(t, released))
	assert.Empty(t, pressed, "other apps' bindings are ignored")

	swayEvent(t, sub, swayEventWorkspace, `{"change":"focus"}`)
	swayEvent(t, sub, swayEventWorkspace, `{"change":"reload"}`)
	assert.Equal(t, "bindsym --no-repeat Mod1+Shift+Mod4+d nop app.divvy:price-check; bindsym --release Mod1+Shift+Mod4+d nop app.divvy:price-check:release",
		next(t, commands), "a reload drops runtime bindings, so all are bound again")

	cancel()
	assert.Equal(t, "unbindsym Mod1+Shift+Mod4+d; unbindsym --release Mod1+Shift+Mod4+d", next(t, commands))
	recv(t, done, "run to return")
	assert.Empty(t, commands)
}

func TestSwayReportsFailedCommands(t *testing.T) {
	testCases := []struct {
		name     string
		reply    string
		expected string
	}{
		{"Refused", `[{"success":true},{"success":false,"error":"Invalid key"}]`, "backend error: sway: Invalid key"},
		{"NotJSON", `ok`, "backend error: sway: invalid character"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			socket, commands, _ := fakeSway(t, tc.reply)
			k := newSwayKeys(socket, "app.divvy")
			err := k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}})
			require.ErrorIs(t, err, platform.ErrBackend)
			require.ErrorContains(t, err, tc.expected)
			next(t, commands)
			assert.Empty(t, k.bound, "nothing counts as bound")
		})
	}
}

func TestSwayWithoutASocket(t *testing.T) {
	k := newSwayKeys(filepath.Join(t.TempDir(), "missing.sock"), "app.divvy")
	require.NoError(t, k.bind(nil), "nothing to bind needs no connection")
	err := k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}})
	require.ErrorIs(t, err, platform.ErrBackend)

	// run keeps retrying until cancelled, and gives up removing bindings quietly.
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, nil, nil)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("run did not stop")
	}
}

// A sway that closes the event connection (a restart) is subscribed to again.
func TestSwayResubscribesAfterTheConnectionCloses(t *testing.T) {
	socket, _, subscribers := fakeSway(t, `[]`)
	k := newSwayKeys(socket, "app.divvy")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		k.run(ctx, nil, nil)
		close(done)
	}()
	first := recv(t, subscribers, "a subscription")
	require.NoError(t, first.Close())
	select {
	case <-subscribers:
	case <-time.After(3 * time.Second):
		t.Fatal("not subscribed again")
	}
	cancel()
	recv(t, done, "run to return")
}

func TestSwayReadRejectsBadReplies(t *testing.T) {
	_, _, err := swayRead(bytes.NewReader([]byte("i3-ip")))
	require.ErrorIs(t, err, platform.ErrBackend, "short header")

	_, _, err = swayRead(bytes.NewReader([]byte("i3-ipX\x00\x00\x00\x00\x00\x00\x00\x00")))
	require.EqualError(t, err, "backend error: sway: not an IPC reply")

	head := []byte(swayMagic + "\x00\x00\x00\x00\x00\x00\x00\x00")
	binary.NativeEndian.PutUint32(head[len(swayMagic):], 10)
	_, _, err = swayRead(bytes.NewReader(append(head, "short"...)))
	require.ErrorIs(t, err, platform.ErrBackend, "short payload")

	var buf bytes.Buffer
	require.NoError(t, swayWrite(&buf, swayEventBinding, []byte("{}")))
	kind, payload, err := swayRead(&buf)
	require.NoError(t, err)
	assert.Equal(t, uint32(swayEventBinding), kind)
	assert.Equal(t, "{}", string(payload))

	require.ErrorIs(t, swayWrite(failingWriter{}, swayRunCommand, nil), platform.ErrBackend)
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, net.ErrClosed }

// A refused rebind after a reload, and a refused unbind on quitting, are logged, not fatal.
func TestSwayKeepsFollowingWhenARebindIsRefused(t *testing.T) {
	socket, commands, subscribers := fakeSway(t, `[{"success":false,"error":"busy"}]`)
	k := newSwayKeys(socket, "app.divvy")
	require.Error(t, k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}))
	next(t, commands)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, nil, nil)
		close(done)
	}()
	sub := recv(t, subscribers, "a subscription")
	swayEvent(t, sub, swayEventWorkspace, `{"change":"reload"}`)
	assert.Equal(t, "bindsym --no-repeat Ctrl+d nop app.divvy:price-check; bindsym --release Ctrl+d nop app.divvy:price-check:release", next(t, commands))

	k.mu.Lock()
	k.bound = []string{"Ctrl+d"}
	k.mu.Unlock()
	cancel()
	recv(t, done, "run to return")
	assert.Equal(t, "unbindsym Ctrl+d; unbindsym --release Ctrl+d", next(t, commands))
	assert.Equal(t, []string{"Ctrl+d"}, k.bound, "still bound as far as Divvy knows")
}

func TestSwayCommandWithoutAReply(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "sway-ipc.sock")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _, _ = swayRead(c)
			c.Close()
		}
	}()
	k := newSwayKeys(socket, "app.divvy")
	err = k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}})
	require.ErrorIs(t, err, platform.ErrBackend)
	require.ErrorContains(t, err, "EOF")

	// The event connection closes the same way: follow returns, for run to retry.
	k.follow(t.Context(), nil, nil)
}

func TestSwayFollowWithoutASocketReturnsAtOnce(t *testing.T) {
	k := newSwayKeys(filepath.Join(t.TempDir(), "missing.sock"), "app.divvy")
	k.follow(t.Context(), nil, nil)
}
