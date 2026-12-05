//go:build linux

package wayland

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Bounds how long the tracker waits for the compositor before checking ctx.
const trackerStep = 200 * time.Millisecond

// The compositor's window list (wlr-foreign-toplevel-management) says whether a window is focused
// or fullscreen and which output it is on, not where on it: the game window's Rect is that output,
// which is exact for a fullscreen game.
type gameTracker struct {
	conn toplevelSource
	once sync.Once

	mu      sync.Mutex
	current *platform.WindowInfo
}

type toplevelSource interface {
	step(timeout time.Duration) error
	game() *platform.WindowInfo
	close()
}

var _ platform.WindowTracker = (*gameTracker)(nil)

func newGameTracker(conn toplevelSource) *gameTracker {
	return &gameTracker{conn: conn, current: conn.game()}
}

// GameWindow implements [platform.WindowTracker].
func (t *gameTracker) GameWindow() (platform.WindowInfo, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current == nil {
		return platform.WindowInfo{}, false
	}
	return *t.current, true
}

// IsGameFocused implements [platform.WindowTracker].
func (t *gameTracker) IsGameFocused() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.current != nil && t.current.Focused
}

// Subscribe implements [platform.WindowTracker]: the events [platform.DiffWindows] makes of each
// change, starting with the game window already open.
func (t *gameTracker) Subscribe(ctx context.Context) (<-chan platform.WindowEvent, error) {
	started := false
	t.once.Do(func() { started = true })
	if !started {
		return nil, platform.Backend("foreign toplevels: already subscribed")
	}
	events := make(chan platform.WindowEvent)
	go func() {
		defer close(events)
		defer t.conn.close()
		var sent *platform.WindowInfo
		for ctx.Err() == nil {
			next := t.conn.game()
			t.mu.Lock()
			t.current = next
			t.mu.Unlock()
			for _, ev := range platform.DiffWindows(sent, next) {
				select {
				case events <- ev:
				case <-ctx.Done():
					return
				}
			}
			sent = next
			if err := t.conn.step(trackerStep); err != nil {
				slog.Debug("game window tracking stopped", "err", err)
				return
			}
		}
	}()
	return events, nil
}
