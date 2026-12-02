//go:build linux

package wayland

import (
	"context"
	"net"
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
	select {
	case s := <-ch:
		return s
	case <-time.After(2 * time.Second):
		t.Fatal("no command")
		return ""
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
