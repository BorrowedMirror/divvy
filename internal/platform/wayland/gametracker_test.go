//go:build linux

package wayland

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// fakeToplevels hands the tracker the next game window state on each step, and fails the step
// once its states run out with err set.
type fakeToplevels struct {
	next chan *platform.WindowInfo
	err  error

	mu     sync.Mutex
	cur    *platform.WindowInfo
	closed bool
}

func newFakeToplevels(initial *platform.WindowInfo) *fakeToplevels {
	return &fakeToplevels{next: make(chan *platform.WindowInfo), cur: initial}
}

func (f *fakeToplevels) step(timeout time.Duration) error {
	select {
	case w, ok := <-f.next:
		if !ok {
			return f.err
		}
		f.mu.Lock()
		f.cur = w
		f.mu.Unlock()
	case <-time.After(timeout):
	}
	return nil
}

func (f *fakeToplevels) game() *platform.WindowInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur
}

func (f *fakeToplevels) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
}

func (f *fakeToplevels) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func game(focused, fullscreen bool) *platform.WindowInfo {
	return &platform.WindowInfo{
		Title: platform.GameWindowTitle, Rect: platform.Rect{Width: 1920, Height: 1080},
		Focused: focused, NativeID: 7, Fullscreen: fullscreen,
	}
}

func TestGameTrackerReportsTheGameAlreadyOpen(t *testing.T) {
	tr := newGameTracker(newFakeToplevels(game(true, false)))
	w, ok := tr.GameWindow()
	require.True(t, ok)
	assert.Equal(t, *game(true, false), w)
	assert.True(t, tr.IsGameFocused())

	tr = newGameTracker(newFakeToplevels(nil))
	_, ok = tr.GameWindow()
	assert.False(t, ok)
	assert.False(t, tr.IsGameFocused())
}

func TestGameTrackerSendsEachChangeUntilCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newFakeToplevels(nil)
		tr := newGameTracker(conn)
		ctx, cancel := context.WithCancel(t.Context())
		events, err := tr.Subscribe(ctx)
		require.NoError(t, err)
		_, err = tr.Subscribe(ctx)
		require.ErrorIs(t, err, platform.ErrBackend, "a second subscription")

		conn.next <- game(true, false)
		assert.Equal(t, platform.WindowEvent{Type: platform.WindowFound, Info: *game(true, false)}, <-events)
		assert.True(t, tr.IsGameFocused())

		conn.next <- game(false, false)
		assert.Equal(t, platform.WindowEvent{Type: platform.WindowFocusChanged, Focused: false}, <-events)
		assert.False(t, tr.IsGameFocused())

		conn.next <- game(false, true)
		assert.Equal(t, platform.WindowEvent{Type: platform.WindowMoved, Rect: game(false, true).Rect, Fullscreen: true}, <-events)

		// Steps that time out without a change send nothing.
		time.Sleep(3 * trackerStep)
		synctest.Wait()
		assert.Empty(t, events)

		conn.next <- nil
		assert.Equal(t, platform.WindowEvent{Type: platform.WindowLost}, <-events)
		_, ok := tr.GameWindow()
		assert.False(t, ok)

		cancel()
		_, open := <-events
		assert.False(t, open)
		assert.True(t, conn.isClosed())
	})
}

// A consumer that stops reading does not keep the tracker alive once ctx is done.
func TestGameTrackerStopsWhileBlockedOnAnUnreadEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newFakeToplevels(game(true, false))
		ctx, cancel := context.WithCancel(t.Context())
		events, err := newGameTracker(conn).Subscribe(ctx)
		require.NoError(t, err)
		synctest.Wait()
		cancel()
		synctest.Wait()
		assert.True(t, conn.isClosed())
		_, open := <-events
		assert.False(t, open)
	})
}

func TestGameTrackerEndsWhenTheConnectionBreaks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newFakeToplevels(nil)
		conn.err = errors.New("connection lost")
		events, err := newGameTracker(conn).Subscribe(t.Context())
		require.NoError(t, err)
		close(conn.next)
		_, open := <-events
		assert.False(t, open)
		assert.True(t, conn.isClosed())
	})
}
