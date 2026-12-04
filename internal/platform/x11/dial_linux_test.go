package x11

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func listenX(t *testing.T) (display string, l net.Listener) {
	t.Helper()
	dir, err := os.MkdirTemp("", "dx") //nolint:usetesting // t.TempDir can exceed the 108-byte socket path limit

	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// A launchd-style display: the socket path, then the display number.
	display = filepath.Join(dir, "x:0")
	l, err = new(net.ListenConfig).Listen(t.Context(), "unix", display)
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return display, l
}

// fakeXServer answers every connection setup with reply, then hangs up. It sends what the
// first client wrote in its setup request.
func fakeXServer(t *testing.T, reply []byte) (display string, request <-chan []byte) {
	t.Helper()
	display, l := listenX(t)
	got := make(chan []byte, 1)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			head := make([]byte, 12)
			if _, err := io.ReadFull(conn, head); err == nil {
				auth := make([]byte, pad4(int(binary.LittleEndian.Uint16(head[6:])))+pad4(int(binary.LittleEndian.Uint16(head[8:]))))
				if _, err := io.ReadFull(conn, auth); err == nil {
					select {
					case got <- append(head, auth...):
					default:
					}
					_, _ = conn.Write(reply)
				}
			}
			_ = conn.Close()
		}
	}()
	return display, got
}

var setupSuccess = []byte{1, 0, 11, 0, 0, 0, 1, 0, 9, 9, 9, 9}

func writeXauth(t *testing.T, entries ...[]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Xauthority")
	require.NoError(t, os.WriteFile(path, bytes.Join(entries, nil), 0o600))
	return path
}

func TestDialRawSendsTheXauthorityCookie(t *testing.T) {
	cookie := bytes.Repeat([]byte{7}, 16)
	t.Setenv("XAUTHORITY", writeXauth(t, xauthEntry(familyWild, "", "0", "MIT-MAGIC-COOKIE-1", cookie)))
	display, request := fakeXServer(t, setupSuccess)

	conn, err := dialRaw(display)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	assert.Equal(t, setupRequest("MIT-MAGIC-COOKIE-1", cookie), <-request)
}

func TestDialRawUsesDisplayFromEnvironment(t *testing.T) {
	t.Setenv("XAUTHORITY", filepath.Join(t.TempDir(), "missing"))
	display, request := fakeXServer(t, setupSuccess)
	t.Setenv("DISPLAY", display)

	conn, err := dialRaw("")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	assert.Equal(t, setupRequest("", nil), <-request, "no Xauthority: no credentials")
}

func TestDialRawFailures(t *testing.T) {
	t.Setenv("XAUTHORITY", filepath.Join(t.TempDir(), "missing"))

	t.Run("BadDisplay", func(t *testing.T) {
		_, err := dialRaw("nocolon")
		require.EqualError(t, err, `bad display string "nocolon"`)
	})
	t.Run("NoServer", func(t *testing.T) {
		display := filepath.Join(t.TempDir(), "none:0")
		_, err := dialRaw(display)
		require.ErrorContains(t, err, "connect to "+display)
	})
	t.Run("Refused", func(t *testing.T) {
		display, _ := fakeXServer(t, []byte{0, 3, 11, 0, 0, 0, 1, 0, 'b', 'a', 'd', 0})
		_, err := dialRaw(display)
		require.EqualError(t, err, "x11 connection refused: bad")
	})
	t.Run("NeedsAuthentication", func(t *testing.T) {
		display, _ := fakeXServer(t, []byte{2, 0, 0, 0, 0, 0, 0, 0})
		_, err := dialRaw(display)
		require.EqualError(t, err, "x11 connection needs further authentication")
	})
	t.Run("HangsUpDuringSetup", func(t *testing.T) {
		display, _ := fakeXServer(t, []byte{1, 0, 11})
		_, err := dialRaw(display)
		require.Error(t, err)
	})
}

func TestDialRawServerHangsUpBeforeSetup(t *testing.T) {
	// dialRaw reads $XAUTHORITY between connecting and writing the setup request; a FIFO holds it
	// there until the server has hung up.
	fifo := filepath.Join(t.TempDir(), "Xauthority")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))
	t.Setenv("XAUTHORITY", fifo)
	display, l := listenX(t)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
		if f, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			_ = f.Close()
		}
	}()
	_, err := dialRaw(display)
	require.ErrorIs(t, err, syscall.EPIPE)
}

func TestXauthority(t *testing.T) {
	local := displayAddr{number: "3"}
	cookie := []byte("cookie")

	t.Run("FromXAUTHORITY", func(t *testing.T) {
		t.Setenv("XAUTHORITY", writeXauth(t,
			xauthEntry(familyWild, "", "1", "MIT-MAGIC-COOKIE-1", []byte("other")),
			xauthEntry(familyWild, "", "3", "MIT-MAGIC-COOKIE-1", cookie)))
		name, data := xauthority(local)
		assert.Equal(t, "MIT-MAGIC-COOKIE-1", name)
		assert.Equal(t, cookie, data)
	})
	t.Run("FromHome", func(t *testing.T) {
		home := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(home, ".Xauthority"), xauthEntry(familyWild, "", "", "MIT-MAGIC-COOKIE-1", cookie), 0o600))
		t.Setenv("XAUTHORITY", "")
		t.Setenv("HOME", home)
		_, data := xauthority(local)
		assert.Equal(t, cookie, data)
	})
	t.Run("NoHome", func(t *testing.T) {
		t.Setenv("XAUTHORITY", "")
		t.Setenv("HOME", "")
		name, data := xauthority(local)
		assert.Empty(t, name)
		assert.Nil(t, data)
	})
	t.Run("MissingFile", func(t *testing.T) {
		t.Setenv("XAUTHORITY", filepath.Join(t.TempDir(), "missing"))
		name, data := xauthority(local)
		assert.Empty(t, name)
		assert.Nil(t, data)
	})
	t.Run("NoMatchingEntry", func(t *testing.T) {
		t.Setenv("XAUTHORITY", writeXauth(t, xauthEntry(familyWild, "", "1", "MIT-MAGIC-COOKIE-1", cookie)))
		name, data := xauthority(local)
		assert.Empty(t, name)
		assert.Nil(t, data)
	})
}
