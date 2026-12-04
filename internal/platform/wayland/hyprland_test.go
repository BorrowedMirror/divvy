//go:build linux

package wayland

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// fakeHyprland serves Hyprland's two sockets in dir: every command on .socket.sock is recorded
// and answered "ok"; the first client of .socket2.sock is handed to the test to send events.
func fakeHyprland(t *testing.T) (dir string, commands <-chan string, events <-chan net.Conn) {
	t.Helper()
	dir = t.TempDir()
	cmds := make(chan string, 16)
	evs := make(chan net.Conn, 1)
	cmdSock, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, ".socket.sock"))
	require.NoError(t, err)
	evSock, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, ".socket2.sock"))
	require.NoError(t, err)
	t.Cleanup(func() { cmdSock.Close(); evSock.Close() })
	go func() {
		for {
			c, err := cmdSock.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 4096)
			n, _ := c.Read(buf)
			cmds <- string(buf[:n])
			_, _ = c.Write([]byte("ok"))
			c.Close()
		}
	}()
	go func() {
		if c, err := evSock.Accept(); err == nil {
			evs <- c
		}
	}()
	return dir, cmds, evs
}

func next(t *testing.T, ch <-chan string) string {
	t.Helper()
	return recv(t, ch, "a command")
}

// recv returns the next value from ch. The deadline only bounds a test that would otherwise
// hang until go test's timeout; a passing test never waits for it.
func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("waited 10s for %s", what)
		var zero T
		return zero
	}
}

func TestHyprlandBindsTheShortcutsAndKeepsThemBound(t *testing.T) {
	dir, commands, events := fakeHyprland(t)
	h := newHyprlandKeys(dir, "app.divvy")

	require.NoError(t, h.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}))
	assert.Equal(t, `eval hl.unbind("CTRL + d"); hl.bind("CTRL + d", hl.dsp.global("app.divvy:price-check"))`, next(t, commands))

	// A changed hotkey: the old key is unbound.
	require.NoError(t, h.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Alt, platform.Ctrl)}}))
	assert.Equal(t, `eval hl.unbind("CTRL + d"); hl.unbind("CTRL + ALT + d"); hl.bind("CTRL + ALT + d", hl.dsp.global("app.divvy:price-check"))`, next(t, commands))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		h.run(ctx, nil, nil)
		close(done)
	}()
	var ev net.Conn
	select {
	case ev = <-events:
	case <-time.After(2 * time.Second):
		t.Fatal("no event subscription")
	}

	// A config reload dropped the runtime binds: they are bound again.
	_, err := ev.Write([]byte("workspace>>1\nconfigreloaded>>\n"))
	require.NoError(t, err)
	assert.Equal(t, `eval hl.unbind("CTRL + ALT + d"); hl.bind("CTRL + ALT + d", hl.dsp.global("app.divvy:price-check"))`, next(t, commands))

	// Quitting removes them.
	cancel()
	assert.Equal(t, `eval hl.unbind("CTRL + ALT + d")`, next(t, commands))
	<-done
}

func TestHyprlandComboNamesEveryModifierAndSkipsUnknownKeys(t *testing.T) {
	dir, commands, _ := fakeHyprland(t)
	h := newHyprlandKeys(dir, "app.divvy")
	assert.True(t, h.viaPortal())
	require.NoError(t, h.bind([]keyBinding{
		{id: "numpad", chord: platform.NewChord("Numpad1")},
		{id: "chat-1", chord: platform.NewChord("F5", platform.Shift, platform.Meta)},
	}))
	assert.Equal(t, `eval hl.unbind("SHIFT + SUPER + F5"); hl.bind("SHIFT + SUPER + F5", hl.dsp.global("app.divvy:chat-1"))`, next(t, commands))
	assert.Equal(t, []string{"SHIFT + SUPER + F5"}, h.bound)
}

func TestHyprlandReportsARefusedEval(t *testing.T) {
	dir := t.TempDir()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, ".socket.sock"))
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 4096))
			_, _ = c.Write([]byte("error: hl is nil\n"))
			c.Close()
		}
	}()

	h := newHyprlandKeys(dir, "app.divvy")
	err = h.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}})
	require.EqualError(t, err, "backend error: hyprland: error: hl is nil")
	assert.Empty(t, h.bound)
}

func TestHyprlandWithoutItsSockets(t *testing.T) {
	h := newHyprlandKeys(t.TempDir(), "app.divvy")
	err := h.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}})
	require.ErrorIs(t, err, platform.ErrBackend)

	// Quitting while Hyprland is gone leaves what it believes bound alone, quietly.
	h.bound = []string{"CTRL + d"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h.run(ctx, nil, nil)
	assert.Equal(t, []string{"CTRL + d"}, h.bound)
	assert.Empty(t, h.want)
}

// A Hyprland that closes the event socket (a restart) is followed again.
func TestHyprlandFollowsAgainAfterTheEventSocketCloses(t *testing.T) {
	dir, _, events := fakeHyprland(t)
	evSock := filepath.Join(dir, ".socket2.sock")
	h := newHyprlandKeys(dir, "app.divvy")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		h.run(ctx, nil, nil)
		close(done)
	}()
	first := <-events
	// fakeHyprland accepts one event client only: serve the second on a fresh listener.
	require.NoError(t, os.Remove(evSock))
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", evSock)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	again := make(chan struct{})
	go func() {
		if c, err := ln.Accept(); err == nil {
			close(again)
			c.Close()
		}
	}()
	require.NoError(t, first.Close())
	select {
	case <-again:
	case <-time.After(3 * time.Second):
		t.Fatal("not followed again")
	}
	cancel()
	<-done
}

func TestHyprlandFollowWithoutItsEventSocketReturnsAtOnce(t *testing.T) {
	newHyprlandKeys(t.TempDir(), "app.divvy").follow(t.Context())
}

// A refused rebind after a config reload is logged, and the next reload tries again.
func TestHyprlandKeepsFollowingWhenARebindIsRefused(t *testing.T) {
	dir := t.TempDir()
	cmdSock, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, ".socket.sock"))
	require.NoError(t, err)
	evSock, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, ".socket2.sock"))
	require.NoError(t, err)
	t.Cleanup(func() { cmdSock.Close(); evSock.Close() })
	evals := make(chan string, 8)
	go func() {
		for {
			c, err := cmdSock.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 4096)
			n, _ := c.Read(buf)
			evals <- string(buf[:n])
			_, _ = c.Write([]byte("lua error"))
			c.Close()
		}
	}()
	events := make(chan net.Conn, 1)
	go func() {
		if c, err := evSock.Accept(); err == nil {
			events <- c
		}
	}()

	h := newHyprlandKeys(dir, "app.divvy")
	require.Error(t, h.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}))
	next(t, evals)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go h.follow(ctx)
	ev := <-events
	for range 2 {
		_, err = ev.Write([]byte("configreloaded>>\n"))
		require.NoError(t, err)
		assert.Equal(t, `eval hl.unbind("CTRL + d"); hl.bind("CTRL + d", hl.dsp.global("app.divvy:price-check"))`, next(t, evals))
	}
}
