//go:build linux

package wayland

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// fakeWayfire answers Wayfire's IPC on one connection: register-binding returns increasing
// binding ids, other methods "ok". Requests are recorded; send writes an event to the client.
func fakeWayfire(t *testing.T) (socket string, requests <-chan map[string]any, send func(map[string]any)) {
	t.Helper()
	socket = filepath.Join(t.TempDir(), "wayfire.sock")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	reqs := make(chan map[string]any, 32)
	conns := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		conns <- c
		next := uint64(1)
		for {
			msg, err := wayfireRead(c)
			if err != nil {
				return
			}
			var req map[string]any
			if json.Unmarshal(msg, &req) != nil {
				return
			}
			reqs <- req
			reply := map[string]any{"result": "ok"}
			if req["method"] == "command/register-binding" {
				reply["binding-id"] = next
				next++
			}
			b, _ := json.Marshal(reply)
			_ = wayfireWrite(c, b)
		}
	}()
	return socket, reqs, func(ev map[string]any) {
		c := recv(t, conns, "a connection")
		conns <- c
		b, _ := json.Marshal(ev)
		require.NoError(t, wayfireWrite(c, b))
	}
}

func nextRequest(t *testing.T, reqs <-chan map[string]any) map[string]any {
	t.Helper()
	return recv(t, reqs, "a request")
}

func TestWayfireBindsEachKeyForPressAndRelease(t *testing.T) {
	socket, reqs, send := fakeWayfire(t)
	k := newWayfireKeys(socket)
	require.NoError(t, k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}))

	pressed, released := make(chan string, 1), make(chan string, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, func(id string) { pressed <- id }, func(id string) { released <- id })
		close(done)
	}()

	press := nextRequest(t, reqs)
	assert.Equal(t, "command/register-binding", press["method"])
	assert.Equal(t, map[string]any{"binding": "<ctrl> KEY_D"}, press["data"])
	rel := nextRequest(t, reqs)
	assert.Equal(t, map[string]any{"binding": "<ctrl> KEY_D", "mode": "release"}, rel["data"])
	// The fake has the requests before the client has read their replies: an event for an id the
	// client has not stored yet would be dropped as another client's.
	require.Eventually(t, func() bool {
		k.idMu.Lock()
		defer k.idMu.Unlock()
		return len(k.ids) == 2
	}, 10*time.Second, 5*time.Millisecond)

	send(map[string]any{"event": "command-binding", "binding-id": 1})
	assert.Equal(t, "price-check", next(t, pressed))
	send(map[string]any{"event": "command-binding", "binding-id": 2})
	assert.Equal(t, "price-check", next(t, released))

	// Quitting unregisters Divvy's own bindings, and nothing else.
	cancel()
	ids := []any{nextRequest(t, reqs)["data"], nextRequest(t, reqs)["data"]}
	assert.ElementsMatch(t, []any{map[string]any{"binding-id": float64(1)}, map[string]any{"binding-id": float64(2)}}, ids)
	recv(t, done, "run to return")
}

// serveWayfire answers each request on each connection to socket with answer's reply; the test
// gets every connection to send raw messages on or close.
func serveWayfire(t *testing.T, answer func(req map[string]any) map[string]any) (socket string, requests <-chan map[string]any, conns <-chan net.Conn) {
	t.Helper()
	socket = filepath.Join(t.TempDir(), "wayfire.sock")
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	reqs := make(chan map[string]any, 32)
	cs := make(chan net.Conn, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			cs <- c
			go func() {
				for {
					msg, err := wayfireRead(c)
					if err != nil {
						return
					}
					var req map[string]any
					if json.Unmarshal(msg, &req) != nil {
						return
					}
					reqs <- req
					b, _ := json.Marshal(answer(req))
					_ = wayfireWrite(c, b)
				}
			}()
		}
	}()
	return socket, reqs, cs
}

func connected(k *wayfireKeys) func() bool {
	return func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		return k.conn != nil
	}
}

func TestWayfireRebindsWhileConnectedAndAfterReconnecting(t *testing.T) {
	ids := make(chan uint64, 64)
	for i := uint64(1); i <= 64; i++ {
		ids <- i
	}
	socket, reqs, conns := serveWayfire(t, func(req map[string]any) map[string]any {
		if req["method"] == "command/register-binding" {
			return map[string]any{"result": "ok", "binding-id": <-ids}
		}
		return map[string]any{"result": "ok"}
	})
	k := newWayfireKeys(socket)
	assert.False(t, k.viaPortal())
	pressed := make(chan string, 4)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, func(id string) { pressed <- id }, func(string) {})
		close(done)
	}()
	first := recv(t, conns, "a connection")
	require.Eventually(t, connected(k), 2*time.Second, 10*time.Millisecond)

	require.NoError(t, k.bind([]keyBinding{
		{id: "numpad", chord: platform.NewChord("Numpad1")},
		{id: "settings", chord: platform.NewChord("Space", platform.Alt, platform.Shift, platform.Meta)},
	}))
	assert.Equal(t, map[string]any{"binding": "<alt> <shift> <super> KEY_SPACE"}, nextRequest(t, reqs)["data"])
	nextRequest(t, reqs)

	// Rebinding unregisters the old pair first.
	require.NoError(t, k.bind([]keyBinding{{id: "settings", chord: platform.NewChord("F12")}}))
	unregistered := []any{nextRequest(t, reqs)["data"], nextRequest(t, reqs)["data"]}
	assert.ElementsMatch(t, []any{map[string]any{"binding-id": float64(1)}, map[string]any{"binding-id": float64(2)}}, unregistered)
	assert.Equal(t, map[string]any{"binding": "KEY_F12"}, nextRequest(t, reqs)["data"])
	assert.Equal(t, map[string]any{"binding": "KEY_F12", "mode": "release"}, nextRequest(t, reqs)["data"])

	// Malformed messages and other bindings' events are ignored.
	require.NoError(t, wayfireWrite(first, []byte("not json")))
	b, _ := json.Marshal(map[string]any{"event": "command-binding", "binding-id": 99})
	require.NoError(t, wayfireWrite(first, b))
	b, _ = json.Marshal(map[string]any{"event": "command-binding", "binding-id": 3})
	require.NoError(t, wayfireWrite(first, b))
	assert.Equal(t, "settings", next(t, pressed))
	assert.Empty(t, pressed)

	// Wayfire went away: its bindings went with the connection, and the reconnect binds anew.
	require.NoError(t, first.Close())
	select {
	case <-conns:
	case <-time.After(3 * time.Second):
		t.Fatal("not reconnected")
	}
	assert.Equal(t, map[string]any{"binding": "KEY_F12"}, nextRequest(t, reqs)["data"], "nothing left to unregister")
	nextRequest(t, reqs)

	cancel()
	recv(t, done, "run to return")
}

func TestWayfireReportsRefusedRequests(t *testing.T) {
	socket, reqs, _ := serveWayfire(t, func(map[string]any) map[string]any {
		return map[string]any{"error": "invalid binding"}
	})
	k := newWayfireKeys(socket)
	binding := []keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}
	require.NoError(t, k.bind(binding), "not connected yet: run binds them")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, func(string) {}, func(string) {})
		close(done)
	}()
	nextRequest(t, reqs)
	require.Eventually(t, connected(k), 2*time.Second, 10*time.Millisecond)

	err := k.bind(binding)
	require.EqualError(t, err, "backend error: wayfire: command/register-binding: invalid binding")
	cancel()
	recv(t, done, "run to return")
}

func TestWayfireWithoutASocketKeepsRetryingUntilCancelled(t *testing.T) {
	k := newWayfireKeys(filepath.Join(t.TempDir(), "missing.sock"))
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

func TestWayfireFraming(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, wayfireWrite(&buf, []byte(`{"a":1}`)))
	assert.Equal(t, []byte{7, 0, 0, 0}, buf.Bytes()[:4])
	msg, err := wayfireRead(&buf)
	require.NoError(t, err)
	assert.JSONEq(t, `{"a":1}`, string(msg))

	_, err = wayfireRead(bytes.NewReader([]byte{9, 0, 0, 0, '{'}))
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, err = wayfireRead(bytes.NewReader([]byte{9}))
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.ErrorIs(t, wayfireWrite(failingWriter{}, nil), platform.ErrBackend)

	k := &wayfireKeys{conn: failingConn{}, replies: make(chan wayfireMessage, 1)}
	require.ErrorIs(t, k.call("command/register-binding", nil, nil), platform.ErrBackend)
}

type failingConn struct{ net.Conn }

func (failingConn) SetWriteDeadline(time.Time) error { return nil }
func (failingConn) Write([]byte) (int, error)        { return 0, net.ErrClosed }

func TestWayfireReportsARefusedUnregister(t *testing.T) {
	socket, reqs, _ := serveWayfire(t, func(req map[string]any) map[string]any {
		if req["method"] == "command/unregister-binding" {
			return map[string]any{"error": "no such binding"}
		}
		return map[string]any{"result": "ok", "binding-id": 1}
	})
	k := newWayfireKeys(socket)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, func(string) {}, func(string) {})
		close(done)
	}()
	require.Eventually(t, connected(k), 2*time.Second, 10*time.Millisecond)
	binding := []keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}
	require.NoError(t, k.bind(binding))
	nextRequest(t, reqs)
	nextRequest(t, reqs)

	err := k.bind(binding)
	require.EqualError(t, err, "backend error: wayfire: command/unregister-binding: no such binding")
	cancel()
	recv(t, done, "run to return")
}

// Replies nobody waits for are dropped once one is queued, so a later call cannot block on them.
func TestWayfireDropsUnexpectedReplies(t *testing.T) {
	socket, _, conns := serveWayfire(t, func(map[string]any) map[string]any { return map[string]any{"result": "ok"} })
	k := newWayfireKeys(socket)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.run(ctx, func(string) {}, func(string) {})
		close(done)
	}()
	c := recv(t, conns, "a connection")
	for range 3 {
		require.NoError(t, wayfireWrite(c, []byte(`{"result":"ok"}`)))
	}
	require.Eventually(t, func() bool { return len(k.replies) == 1 }, 2*time.Second, 10*time.Millisecond)
	cancel()
	recv(t, done, "run to return")
}

func TestWayfireFollowWithoutASocketReturnsAtOnce(t *testing.T) {
	newWayfireKeys(filepath.Join(t.TempDir(), "missing.sock")).follow(t.Context(), nil, nil)
}
