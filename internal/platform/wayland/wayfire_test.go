//go:build linux

package wayland

import (
	"context"
	"encoding/json"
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
		c := <-conns
		conns <- c
		b, _ := json.Marshal(ev)
		require.NoError(t, wayfireWrite(c, b))
	}
}

func nextRequest(t *testing.T, reqs <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case r := <-reqs:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("no request")
		return nil
	}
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

	send(map[string]any{"event": "command-binding", "binding-id": 1})
	assert.Equal(t, "price-check", <-pressed)
	send(map[string]any{"event": "command-binding", "binding-id": 2})
	assert.Equal(t, "price-check", <-released)

	// Quitting unregisters Divvy's own bindings, and nothing else.
	cancel()
	ids := []any{nextRequest(t, reqs)["data"], nextRequest(t, reqs)["data"]}
	assert.ElementsMatch(t, []any{map[string]any{"binding-id": float64(1)}, map[string]any{"binding-id": float64(2)}}, ids)
	<-done
}
