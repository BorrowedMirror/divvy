package x11

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestFailedStartsFreeTheirSlot(t *testing.T) {
	l := newListener(noDisplay, false)
	for range 2 {
		_, err := l.Start(t.Context())
		require.ErrorIs(t, err, platform.ErrBackend, "a failed Start must not leave the hook taken")
	}
	assert.False(t, hookStarted.Load())

	tr := newTracker(nil, noDisplay)
	for range 2 {
		_, err := tr.Subscribe(t.Context())
		require.ErrorIs(t, err, platform.ErrBackend, "a failed Subscribe must not leave the tracker subscribed")
	}
	assert.False(t, tr.subscribed.Load())
}

func TestOverlayNeedsAWindow(t *testing.T) {
	_, err := newOverlay(noDisplay, 0)
	require.ErrorIs(t, err, platform.ErrBackend)
	_, err = newOverlay(noDisplay, 42)
	require.ErrorIs(t, err, platform.ErrBackend, "no X server")
	_, err = overlayFromNative(noDisplay, nil)
	require.ErrorIs(t, err, platform.ErrUnsupported)
}

func TestGTKOnlyOverlayCallsNeedAGTKWindow(t *testing.T) {
	o := &overlay{}
	require.ErrorIs(t, o.RefuseFocus(), platform.ErrUnsupported)
	require.ErrorIs(t, o.MarkToolWindow("Divvy"), platform.ErrUnsupported)
	require.ErrorIs(t, o.SetUtility(true), platform.ErrUnsupported)
}

func TestSharedHelpersWithoutXServer(t *testing.T) {
	for _, id := range []uint64{0, math.MaxUint32 + 1} {
		require.ErrorIs(t, activateWindow(noDisplay, id), platform.ErrBackend, "window id %d", id)
	}
	require.ErrorIs(t, activateWindow(noDisplay, 1), platform.ErrBackend)
	_, _, ok := cursor(noDisplay)
	assert.False(t, ok)
	shared.Lock()
	defer shared.Unlock()
	assert.Nil(t, shared.conn)
}

func TestConnectFailsWhenTheServerHangsUpAfterSetup(t *testing.T) {
	// The fake server registers no extensions; the next real connection must still do it.
	extRegistry.Lock()
	registered := extRegistry.done
	extRegistry.Unlock()
	t.Cleanup(func() {
		extRegistry.Lock()
		extRegistry.done = registered
		extRegistry.Unlock()
	})
	setup := xproto.SetupInfo{
		Status: 1, ProtocolMajorVersion: 11, ResourceIdMask: 0x1fffff, MaximumRequestLength: 0xffff,
		MinKeycode: 8, MaxKeycode: 255, RootsLen: 1, Roots: []xproto.ScreenInfo{{Root: 0x100}},
	}.Bytes()
	binary.LittleEndian.PutUint16(setup[6:], uint16((len(setup)-8)/4))
	display, _ := fakeXServer(t, setup)

	_, err := connect(display, nil)
	require.ErrorIs(t, err, platform.ErrBackend)
	require.ErrorContains(t, err, "intern _NET_ACTIVE_WINDOW")
}
