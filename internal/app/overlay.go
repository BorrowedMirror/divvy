package app

import (
	"log/slog"
	"math"
	"runtime"
	"time"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// The price panel: placing the card beside the cursor, covering the game while unpinned,
// keeping focus against the game, resizing and dragging.

func (f *Flow) gameWindow() (platform.WindowInfo, bool) {
	p := f.st.platform
	if p == nil || !p.Capabilities.WindowTracking || f.st.backend == platform.BackendWayland {
		return platform.WindowInfo{}, false
	}
	g, ok := p.WindowTracker.GameWindow()
	if !ok || g.Rect.Width == 0 || g.Rect.Height == 0 {
		return platform.WindowInfo{}, false
	}
	return g, true
}

func (f *Flow) waylandGame() (platform.WindowInfo, bool) {
	// The Wayland-native tracker's Rect is the output the game is on (logical px), not the window.
	p := f.st.platform
	if p == nil || f.st.backend != platform.BackendWayland {
		return platform.WindowInfo{}, false
	}
	g, ok := p.WindowTracker.GameWindow()
	if !ok || g.Rect.Width == 0 || g.Rect.Height == 0 {
		return platform.WindowInfo{}, false
	}
	return g, true
}

func (f *Flow) toGameOutput(w Window) {
	// Wayland-native: on the game's output, not whichever output has focus.
	if g, ok := f.waylandGame(); ok {
		f.d.MoveToOutput(w, g.Rect.X+int32(g.Rect.Width/2), g.Rect.Y+int32(g.Rect.Height/2))
	}
}

func (f *Flow) gameWindowIfUnpinned() (platform.WindowInfo, bool) {
	if f.st.pinned.Load() {
		return platform.WindowInfo{}, false
	}
	return f.gameWindow()
}

func (f *Flow) gameID() *uint64 {
	if g, ok := f.gameWindow(); ok {
		return new(g.NativeID)
	}
	return nil
}

func (f *Flow) coverGame(w Window, r platform.Rect, fullscreen bool) {
	// Tracker rects are physical pixels everywhere except macOS, where Core Graphics reports
	// points.
	if macPoints {
		w.SetLogicalBounds(float64(r.X), float64(r.Y), float64(r.Width), float64(r.Height))
	} else {
		w.SetPosition(r.X, r.Y)
		w.SetSize(int32(r.Width), int32(r.Height))
	}
	f.d.SetFullscreen(w, fullscreen)
}

func (f *Flow) roundCard(w Window, width, height, zoom float64) {
	// width and height are logical px.
	scale := w.ScaleFactor()
	px := func(v float64) int32 { return max(physical(v, scale), 0) }
	f.d.RoundWindow(w, px(width), px(height), px(cardRadius*zoom))
}

func coverLayout(card point, game platform.Rect, scale, zoom float64) ipc.OverlayLayout {
	// card is on screen, in physical px. The web view is zoomed by the panel scale: its CSS
	// pixels are zoom logical pixels.
	x, y := cardInWindow(card.X, card.Y, game, scale, macPoints)
	return ipc.OverlayLayout{Cover: true, X: x / zoom, Y: y / zoom}
}

// Logical px from the top of the output, when the cursor is unknown.
const waylandCardTop = 48

func (f *Flow) waylandLayout(zoom float64) ipc.OverlayLayout {
	// The window covers its output: unpinned with the dimmed backdrop, pinned clear, where only
	// the card takes input. The web view keeps the card inside the window, so an x past the
	// right edge puts it against that edge. The card goes where it was dragged while shown, and
	// with the last-position setting; else by the side setting, beside the cursor the game's
	// pointer gave (through Divvy's Vulkan layer), or at the top right without one.
	st := f.st
	l := ipc.OverlayLayout{Cover: true, Clear: st.pinned.Load(), X: math.MaxInt32, Y: waylandCardTop / zoom}
	side := st.Settings().Overlay.Side
	if x, y, ok := st.cardSpot(); ok && (side == config.SideLast || st.cardMoved.Load()) {
		l.X, l.Y = x, y
		return l
	}
	cx, cy, ok := f.gameCursor()
	if !ok {
		if side == config.SideLeft {
			l.X = 0
		}
		return l
	}
	area := Area{Width: math.MaxInt32 / 2, Height: math.MaxInt32 / 2}
	if g, ok := f.waylandGame(); ok {
		area = Area{Width: int32(g.Rect.Width), Height: int32(g.Rect.Height)}
	}
	_, height := st.cardPosition()
	width := int32(math.Ceil(st.cardWidthCSS() * zoom))
	x, y := panelPosition(side, int32(cx), int32(cy), width, int32(math.Ceil(height)), area)
	l.X, l.Y = float64(x)/zoom, float64(y)/zoom
	return l
}

func (f *Flow) gameCursor() (x, y float64, ok bool) {
	p := f.st.platform
	if p == nil {
		return 0, 0, false
	}
	c, ok := p.Hotkeys.(platform.GameCursor)
	if !ok {
		return 0, 0, false
	}
	return c.GameCursor()
}

func (f *Flow) setCardRegion(w Window) {
	// Input only where the card is when the window is clear (pinned), else everywhere: a click
	// on the backdrop closes an unpinned panel.
	var r platform.Rect
	if f.st.layout().Clear {
		b := f.st.cardBox()
		zoom := f.st.Settings().Overlay.Scale
		r = platform.Rect{
			X: int32(math.Floor(b.x * zoom)), Y: int32(math.Floor(b.y * zoom)),
			Width: uint32(math.Ceil(b.width * zoom)), Height: uint32(math.Ceil(b.height * zoom)),
		}
		if r.Width == 0 || r.Height == 0 {
			// Not drawn yet: the whole window until the web view reports the card.
			r = platform.Rect{}
		}
	}
	f.d.SetInputRegion(w, r)
}

// cardKeyboard gives a pinned Wayland-native panel the keyboard while the user edits one of its
// fields, and takes it back when the pointer leaves the card: without it, hovering the card
// would not move the game's keyboard focus (and keys held in the game would stick).
func (f *Flow) cardKeyboard(want bool) {
	st := f.st
	if st.backend != platform.BackendWayland || !st.pinned.Load() || !st.overlayVisible.Load() || !st.layout().Cover {
		return
	}
	mode := platform.KeyboardNone
	if want {
		mode = platform.KeyboardExclusive
	}
	f.d.CoverOutput(f.d.Overlay(), true, mode)
}

const keyboardFallback = 250 * time.Millisecond

// Some compositors (sway 1.10) do not focus a surface that opens with the keyboard on demand.
// Exclusive is the last resort: no other window can be typed in until w closes.
func (f *Flow) ensureKeyboard(w Window, wanted func() bool) {
	f.goSafe("keyboard fallback", func() {
		if !f.sleep(keyboardFallback) || !wanted() || w.IsFocused() {
			return
		}
		slog.Debug("covering window not focused; taking the keyboard exclusively")
		f.d.CoverOutput(w, true, platform.KeyboardExclusive)
	})
}

func (f *Flow) ensurePanelKeyboard() {
	st := f.st
	if st.backend != platform.BackendWayland || st.pinned.Load() || !st.layout().Cover {
		return
	}
	seq := st.showSeq.Load()
	f.ensureKeyboard(f.d.Overlay(), func() bool { return f.shown(seq) && !st.pinned.Load() })
}

// cardRegion is the card's box in a covering window (CSS px), reported by the web view
// whenever it changes.
func (f *Flow) cardRegion(x, y, width, height float64) {
	f.st.setCardBox(cardBox{x: x, y: y, width: width, height: height})
	if f.st.backend == platform.BackendWayland && f.st.layout().Cover {
		f.setCardRegion(f.d.Overlay())
	}
}

func (f *Flow) setLayout(layout ipc.OverlayLayout) {
	f.st.setLayout(layout)
	f.emit(ipc.EventOverlayLayout, layout)
	f.updatePanelDimmed()
}

func (f *Flow) updatePanelDimmed() {
	l := f.st.layout()
	on := f.st.overlayVisible.Load() && l.Cover && !l.Clear
	// Settings over the game leave out their own dim while the panel's backdrop dims it, or the
	// two would stack.
	if f.st.panelDimmed.Swap(on) == on || !f.d.Settings().IsVisible() {
		return
	}
	f.d.Settings().ExecJS(settingsDimmedJS(on))
}

func settingsDimmedJS(dimmed bool) string {
	flag := "0"
	if dimmed {
		flag = "1"
	}
	return "document.documentElement.dataset.dimmed = '" + flag + "'"
}

func (f *Flow) layoutOverlay(w Window, card point) {
	// card is on screen, in physical px.
	st := f.st
	zoom := st.Settings().Overlay.Scale
	_, height := st.cardPosition()
	st.setCardPosition(card)
	// Wayland-native, where the game window's position is unknown, the window covers the whole
	// output.
	if st.backend == platform.BackendWayland {
		f.toGameOutput(w)
	}
	keyboard := platform.KeyboardOnDemand
	if st.pinned.Load() {
		keyboard = platform.KeyboardNone
	}
	if st.backend == platform.BackendWayland && f.d.CoverOutput(w, true, keyboard) {
		f.setLayout(f.waylandLayout(zoom))
		f.setCardRegion(w)
		return
	}
	// Unpinned over a tracked game window, the window covers the game (dimmed backdrop, the card
	// drawn inside), so the pointer never enters the game and focus-follows-mouse WMs (openbox)
	// cannot hand focus back to it; a backdrop click closes the panel.
	if g, ok := f.gameWindowIfUnpinned(); ok {
		f.coverGame(w, g.Rect, g.Fullscreen)
		f.d.RoundWindow(w, 0, 0, 0)
		f.setLayout(coverLayout(card, g.Rect, w.ScaleFactor(), zoom))
		return
	}
	// Pinned (or without a tracked game), the window is just the card, so the game stays usable
	// around it.
	width := st.cardWidthCSS() * zoom
	f.d.SetFullscreen(w, false)
	w.SetLogicalSize(width, height)
	f.roundCard(w, width, height, zoom)
	w.SetPosition(card.X, card.Y)
	f.setLayout(ipc.OverlayLayout{})
}

func (f *Flow) showOverlay() {
	f.dismissNotice()
	st := f.st
	w := f.d.Overlay()
	scale := w.ScaleFactor()
	card, height := st.cardPosition()
	if cx, cy, ok := f.d.CursorPosition(); ok {
		settings := st.Settings()
		sizeW := physical(st.cardWidthCSS()*settings.Overlay.Scale, scale)
		sizeH := physical(height, scale)
		if screen, ok := f.d.MonitorAt(cx, cy); ok {
			// Edges are the game window's when it is tracked (physical px, not macOS points).
			// The whole monitor otherwise, docks included: like a fullscreen game, the card may
			// sit right at the top.
			area := screen
			if g, ok := f.gameWindow(); ok && !macPoints {
				area = intersect(cardBounds(g.Rect), screen)
			}
			side := settings.Overlay.Side
			var x, y int32
			if last, ok := st.droppedPosition(); side == config.SideLast && ok {
				x, y = clampInto(last.X, last.Y, sizeW, sizeH, screen)
			} else {
				x, y = panelPosition(side, int32(cx), int32(cy), sizeW, sizeH, area)
			}
			// Layer-shell surfaces ignore positions; anchor them to the output edge instead.
			if st.backend == platform.BackendWayland {
				right := x > area.X+area.Width/2
				edge := x - area.X
				if right {
					edge = area.X + area.Width - (x + sizeW)
				}
				if err := f.d.AnchorLayer(w, right, y-area.Y, max(edge, 0)); err != nil {
					st.RecordError("layer-shell anchor", err)
				}
			}
			card = point{x, y}
		}
	}
	st.cardMoved.Store(false)
	f.layoutOverlay(w, card)
	w.Show()
	// A focused fullscreen game can sit above "always on top" windows (openbox and other X11
	// WMs), so explicitly stack the panel above the game and give it keyboard focus (Esc,
	// scrolling, filter editing). hideOverlay hands focus back to the game.
	gameID := f.gameID()
	if err := f.d.BringToFront(w, gameID, true); err != nil {
		st.RecordError("overlay raise", err)
	}
	st.overlayVisible.Store(true)
	f.updatePanelDimmed()
	seq := st.showSeq.Add(1)
	f.startFocusGuard(seq, gameID)
	f.ensurePanelKeyboard()
	f.reassertCardPosition(seq)
	f.startPinnedHover(seq, gameID)
	f.emitOverlayState()
}

func (f *Flow) hideOverlay() {
	w := f.d.Overlay()
	hadFocus := w.IsFocused()
	// Hidden before the game gets focus back, or the focus guard re-shows the panel.
	f.st.overlayVisible.Store(false)
	f.updatePanelDimmed()
	w.Hide()
	if hadFocus {
		f.d.RefocusGame(f.gameID())
	}
	f.st.resizingCard.Store(false)
	f.setPinned(false)
	f.emitOverlayState()
}

// shown reports whether the panel is still showing the show numbered seq.
func (f *Flow) shown(seq uint64) bool {
	return f.st.showSeq.Load() == seq && f.st.overlayVisible.Load()
}

func (f *Flow) reassertCardPosition(seq uint64) {
	// X11 WMs (openbox) keep a newly mapped window out of docks' reserved strips (polybar), so a
	// card placed at the very top opens below the dock, but once the window is mapped a move is
	// honoured: repeat the position shortly after showing it.
	if runtime.GOOS != "linux" || f.st.backend == platform.BackendWayland {
		return
	}
	f.goSafe("reassert card position", func() {
		st := f.st
		for _, delay := range []time.Duration{60 * time.Millisecond, 250 * time.Millisecond} {
			if !f.sleep(delay) || !f.shown(seq) || st.layout().Cover || st.dragging() {
				return
			}
			card, _ := st.cardPosition()
			// Straight to X11: GTK skips a move to where it believes the window already is.
			if err := f.d.MoveDirect(f.d.Overlay(), card.X, card.Y); err != nil {
				slog.Debug("reassert card position", "err", err)
			}
		}
	})
}

const (
	// focusGuard is how long after showing the panel the focus guard watches for the game
	// taking focus back.
	focusGuard = 1500 * time.Millisecond
	focusPoll  = 100 * time.Millisecond
	// Per show, to avoid a focus tug-of-war with the game.
	maxRefocus = 3
)

func (f *Flow) startFocusGuard(seq uint64, gameID *uint64) {
	// Linux/X11: Wine re-activates a fullscreen game shortly after it loses focus, and holds an
	// X pointer grab while it is active. Keep focus on the panel for a moment so Wine releases it.
	if runtime.GOOS != "linux" || f.st.backend != platform.BackendX11 || gameID == nil {
		return
	}
	f.goSafe("focus guard", func() {
		st := f.st
		refocused := 0
		for range focusGuard / focusPoll {
			if !f.sleep(focusPoll) || !f.shown(seq) {
				return
			}
			// A pinned panel lets the game have focus (hover it, focus-follows-mouse); only the
			// unpinned panel, which covers the game, is kept focused against Wine re-activating it.
			if st.platform.WindowTracker.IsGameFocused() && !st.pinned.Load() && refocused < maxRefocus {
				refocused++
				slog.Debug("game took focus back; re-focusing the panel", "attempt", refocused)
				if err := f.d.BringToFront(f.d.Overlay(), gameID, true); err != nil {
					slog.Debug("re-focus the panel", "err", err)
				}
			}
		}
	})
}

const (
	hoverFocusDelay = 150 * time.Millisecond
	hoverPoll       = 50 * time.Millisecond
	overlayIdlePoll = 250 * time.Millisecond
)

func (f *Flow) startPinnedHover(seq uint64, gameID *uint64) {
	// A pinned panel does not cover the game, and while a Proton/Wine game is focused it holds
	// an X pointer grab, so the WM never sees the pointer enter the panel and focus-follows-mouse
	// cannot focus it. Poll the cursor (the query works under a grab) and activate the panel when
	// the cursor rests on it; Wine then releases its grab.
	if gameID == nil || !f.st.pinned.Load() {
		return
	}
	f.goSafe("pinned hover", func() {
		st := f.st
		var insideSince time.Time
		for f.sleep(hoverPoll) && f.shown(seq) && st.pinned.Load() {
			w := f.d.Overlay()
			cx, cy, ok := f.d.CursorPosition()
			if !ok {
				continue
			}
			x, y, wd, ht := w.Bounds()
			if !pointInRect(cx, cy, float64(x), float64(y), float64(wd), float64(ht)) {
				insideSince = time.Time{}
				continue
			}
			if insideSince.IsZero() {
				insideSince = time.Now()
			}
			if time.Since(insideSince) >= hoverFocusDelay && !w.IsFocused() {
				if err := f.d.BringToFront(w, gameID, true); err != nil {
					st.RecordError("focus pinned panel", err)
				}
				// Once per hover: leave and come back to focus it again.
				insideSince = time.Now().Add(time.Hour)
			}
		}
	})
}

func (f *Flow) setOverlayPinned(pinned bool) {
	st := f.st
	f.setPinned(pinned)
	if st.overlayVisible.Load() {
		w := f.d.Overlay()
		card, _ := st.cardPosition()
		f.layoutOverlay(w, card)
		if err := f.d.BringToFront(w, f.gameID(), true); err != nil {
			st.RecordError("overlay focus", err)
		}
		f.ensurePanelKeyboard()
	}
	f.emitOverlayState()
}

func (f *Flow) dragLayer(phase ipc.DragPhase, x, y float64) error {
	// Wayland gives no cursor position, but the covering window does not move, so the pointer's
	// position in it (x, y: CSS px) is steady: the card follows it from where it was grabbed.
	st := f.st
	l := st.layout()
	if !l.Cover {
		return nil
	}
	if phase == ipc.DragStart {
		b := st.cardBox()
		st.beginDrag(dragOrigin{cursorX: x, cursorY: y, left: b.x, top: b.y})
		return nil
	}
	origin, ok := st.dragStart()
	if !ok {
		return nil
	}
	if phase == ipc.DragEnd {
		st.endDrag()
	}
	l.X, l.Y = origin.left+x-origin.cursorX, origin.top+y-origin.cursorY
	st.setCardSpot(l.X, l.Y)
	st.cardMoved.Store(true)
	if phase == ipc.DragEnd {
		st.savePositions()
	}
	f.setLayout(l)
	return nil
}

func (f *Flow) resizeOverlay(width, height float64) {
	// Measured by the web view: height in logical px, width in CSS px.
	st := f.st
	w := f.d.Overlay()
	scale := w.ScaleFactor()
	x, y, _, _ := w.Bounds()
	monitor, haveMonitor := f.d.MonitorAt(float64(x), float64(y))
	screenW, screenH := math.Inf(1), math.Inf(1)
	if haveMonitor {
		screenW, screenH = float64(monitor.Width)/scale, float64(monitor.Height)/scale
	}
	zoom := st.Settings().Overlay.Scale
	h := fitOverlayHeight(height*zoom, screenH)
	// The card is as wide as the panel width setting, or wider with results beside the filters,
	// and narrower only while it is being resized; never wider than the screen.
	const minCSS = config.PanelWidthMin
	maxCSS := 4000.0
	if haveMonitor {
		maxCSS = screenW / zoom
	}
	if math.IsNaN(width) {
		width = float64(st.Settings().Overlay.Width)
	}
	cssWidth := min(max(width, minCSS), max(maxCSS, minCSS))
	logicalWidth := cssWidth * zoom
	// Moving the window under the grip would move the pointer within it and resize further,
	// so while it is resized the window only grows into the room it has.
	resizing := st.resizingCard.Load()
	if resizing && haveMonitor && !st.layout().Cover {
		roomW := float64(monitor.X+monitor.Width-x) / scale
		roomH := float64(monitor.Y+monitor.Height-y) / scale
		logicalWidth = max(min(logicalWidth, roomW), minCSS*zoom)
		cssWidth = logicalWidth / zoom
		h = max(min(h, roomH), minOverlayHeight)
	}
	st.setCardSize(h, cssWidth)

	// Covering the game: the window stays game-sized. A card the user has not moved is pulled
	// up when its content grows past the bottom of the game.
	if st.layout().Cover {
		if g, ok := f.gameWindow(); ok && !st.cardMoved.Load() && !resizing {
			card, _ := st.cardPosition()
			b := cardBounds(g.Rect)
			if ny := keepOnScreen(card.Y, physical(h, scale), b.Y, b.Height); ny != card.Y {
				card.Y = ny
				st.setCardPosition(card)
				f.setLayout(coverLayout(card, g.Rect, scale, zoom))
			}
		}
		return
	}
	w.SetLogicalSize(logicalWidth, h)
	f.roundCard(w, logicalWidth, h, zoom)
	if haveMonitor && !resizing {
		nx := keepOnScreen(x, physical(logicalWidth, scale), monitor.X, monitor.Width)
		ny := keepOnScreen(y, physical(h, scale), monitor.Y, monitor.Height)
		if nx != x || ny != y {
			w.SetPosition(nx, ny)
			st.setCardPosition(point{nx, ny})
		}
	}
}

func (f *Flow) resizeCard(active bool) {
	f.st.resizingCard.Store(active)
}

func (f *Flow) dragCard(phase ipc.DragPhase, x, y float64) error {
	st := f.st
	if st.backend == platform.BackendWayland {
		return f.dragLayer(phase, x, y)
	}
	w := f.d.Overlay()
	// The web view's x, y (CSS px in the window) are not used here: its screen coordinates go
	// stale while the window moves under the pointer, so the cursor is read here.
	cx, cy, ok := f.d.CursorPosition()
	if !ok {
		return ipc.NewError(ipc.KindInternal, "cursor position unavailable")
	}
	if phase == ipc.DragStart {
		card, _ := st.cardPosition()
		st.beginDrag(dragOrigin{cursorX: cx, cursorY: cy, card: card})
		st.cardMoved.Store(true)
		return nil
	}
	origin, ok := st.dragStart()
	if !ok {
		return nil
	}
	card := point{
		X: origin.card.X + int32(math.Round(cx-origin.cursorX)),
		Y: origin.card.Y + int32(math.Round(cy-origin.cursorY)),
	}
	cover := st.layout().Cover
	g, haveGame := f.gameWindow()
	zoom := st.Settings().Overlay.Scale
	// Over the game, keep the card's left edge on the game and at least 120 CSS px of it
	// visible (the web view applies the same rule).
	if cover && haveGame {
		px := w.ScaleFactor() * zoom
		width := int32(math.Round(st.cardWidthCSS() * px))
		visible := int32(math.Round(120 * px))
		b := cardBounds(g.Rect)
		card.X = min(max(card.X, b.X), max(b.X+b.Width-width, b.X))
		card.Y = min(max(card.Y, b.Y), max(b.Y+b.Height-visible, b.Y))
	}
	st.setCardPosition(card)
	switch {
	case cover && haveGame:
		f.setLayout(coverLayout(card, g.Rect, w.ScaleFactor(), zoom))
	case !cover:
		w.SetPosition(card.X, card.Y)
	}
	if phase == ipc.DragEnd {
		st.endDrag()
		st.setDroppedPosition(card) // for `Position: Last`
	}
	return nil
}
