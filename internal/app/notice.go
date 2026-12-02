package app

import (
	"math"
	"time"

	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// The ready notice: a small card shown over the game window for a few seconds when Divvy finds
// it, so the user knows Divvy is running. It never takes focus or mouse input.

const (
	// Logical px.
	noticeWidth, noticeHeight = 300.0, 64.0
	// Its fade included.
	noticeDuration = 4 * time.Second
	// noticeHeightFraction is where the notice's centre sits, as a fraction of the game
	// window's height from its top: below the middle, clear of the character and menus.
	noticeHeightFraction = 2.0 / 3.0
	// Logical px, matching web/src/index.css.
	noticeRadius = 10.0
)

func noticeOrigin(game platform.Rect, width, height float64) (x, y float64) {
	x = float64(game.X) + (float64(game.Width)-width)/2
	y = float64(game.Y) + float64(game.Height)*noticeHeightFraction - height/2
	return x, y
}

func (f *Flow) gameFound(game platform.Rect) {
	// game is in tracker coordinates: physical px, macOS points.
	if !f.st.Settings().Overlay.ReadyNotice || game.Width == 0 || game.Height == 0 {
		return
	}
	gen := f.noticeGen.Add(1)
	w := f.d.Notice()
	f.placeNotice(w, game)
	f.emit(ipc.EventReadyNotice, ipc.ReadyNotice{DurationMS: uint32(noticeDuration.Milliseconds())})
	f.d.ShowInactive(w)
	// Stacked above a fullscreen game like the pinned panel, without taking its focus.
	if err := f.d.BringToFront(w, f.gameID(), false); err != nil {
		f.st.RecordError("ready notice", err)
	}
	f.goSafe("ready notice", func() {
		if f.sleep(noticeDuration) && f.noticeGen.Load() == gen {
			w.Hide()
		}
	})
}

func (f *Flow) gameMoved(game platform.Rect) {
	// A game that is starting up often moves its window to its monitor and goes fullscreen.
	if w := f.d.Notice(); w.IsVisible() && game.Width > 0 && game.Height > 0 {
		f.placeNotice(w, game)
	}
}

func (f *Flow) gameLost() {
	f.dismissNotice()
	// Pinned or not: there is nothing left for the panel to sit over.
	if f.st.overlayVisible.Load() {
		f.hideOverlay()
	}
	for _, w := range []Window{f.d.Overlay(), f.d.Notice(), f.d.Settings()} {
		f.d.DetachFromGame(w)
	}
}

func (f *Flow) dismissNotice() {
	f.noticeGen.Add(1)
	if w := f.d.Notice(); w.IsVisible() {
		w.Hide()
	}
}

func (f *Flow) placeNotice(w Window, game platform.Rect) {
	if f.st.backend == platform.BackendWayland {
		// A layer surface: game is its output (logical px), and the notice is centred on it by
		// its distance from the right edge.
		x, y := noticeOrigin(game, noticeWidth, noticeHeight)
		f.toGameOutput(w)
		side := int32(math.Round(float64(game.X) + float64(game.Width) - x - noticeWidth))
		if err := f.d.AnchorLayer(w, true, int32(math.Round(y))-game.Y, max(side, 0)); err != nil {
			f.st.RecordError("ready notice", err)
		}
		return
	}
	if macPoints {
		x, y := noticeOrigin(game, noticeWidth, noticeHeight)
		w.SetLogicalBounds(x, y, noticeWidth, noticeHeight)
		return
	}
	scale := w.ScaleFactor()
	width, height := physical(noticeWidth, scale), physical(noticeHeight, scale)
	x, y := noticeOrigin(game, float64(width), float64(height))
	w.SetSize(width, height)
	w.SetPosition(int32(math.Round(x)), int32(math.Round(y)))
	// A window shape keeps the corners round without a compositor.
	f.d.RoundWindow(w, width, height, physical(noticeRadius, scale))
}
