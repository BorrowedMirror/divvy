package app

import (
	"math"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Area is an integer rectangle in physical pixels.
type Area struct {
	X, Y, Width, Height int32
}

// point is a screen position in physical pixels.
type point struct{ X, Y int32 }

const (
	// Logical px, matching the overlay window's size.
	cardWidth = 420.0
	// Until the web view has measured the card (logical px).
	cardHeight = 560.0
	// Logical px, matching the CSS.
	cardRadius = 12.0
	// Logical px, so the header and empty state always fit.
	minOverlayHeight = 120.0
	// Kept between the overlay and the top/bottom of the monitor (logical px).
	overlayScreenMargin = 8.0
)

func overlayPosition(cx, cy, w, h int32, screen Area) (x, y int32) {
	const gap = 24
	right := screen.X + screen.Width
	bottom := screen.Y + screen.Height
	// Beside the cursor, flipped to its left when it would overflow the right edge.
	if cx+gap+w <= right {
		x = cx + gap
	} else {
		x = max(cx-gap-w, screen.X)
	}
	y = min(max(cy-h/2, screen.Y), max(bottom-h, screen.Y))
	return x, y
}

func panelPosition(side config.OverlaySide, cx, cy, w, h int32, area Area) (x, y int32) {
	// area is the game window when tracked, else the monitor. Every side keeps the cursor
	// placement's y: vertically centred on the cursor and clamped.
	const edge = 8
	x, y = overlayPosition(cx, cy, w, h, area)
	switch side {
	case config.SideLeft:
		return area.X + edge, y
	case config.SideRight:
		return max(area.X+area.Width-w-edge, area.X), y
	default: // SideCursor, SideLast
		return x, y
	}
}

func fitOverlayHeight(wanted, monitorHeight float64) float64 {
	// All heights are logical px.
	if math.IsNaN(wanted) || math.IsInf(wanted, 0) {
		return minOverlayHeight
	}
	hi := max(monitorHeight-2*overlayScreenMargin, minOverlayHeight)
	if math.IsNaN(hi) { // an unknown monitor height allows only the minimum
		hi = minOverlayHeight
	}
	return min(max(math.Ceil(wanted), minOverlayHeight), hi)
}

func keepOnScreen(pos, size, start, extent int32) int32 {
	// Physical px on either axis; the result is the window's start edge, and the monitor spans
	// start .. start+extent.
	end := start + extent
	if pos+size > end {
		return max(end-size, start)
	}
	return max(pos, start)
}

func cardInWindow(cardX, cardY int32, game platform.Rect, scale float64, points bool) (x, y float64) {
	// cardX, cardY are physical px and the result is logical px. points: the game rect is in
	// logical points (macOS) rather than pixels.
	if !(scale > 0) {
		scale = 1
	}
	cx, cy := float64(cardX)/scale, float64(cardY)/scale
	gx, gy := float64(game.X), float64(game.Y)
	if !points {
		gx, gy = gx/scale, gy/scale
	}
	return max(cx-gx, 0), max(cy-gy, 0)
}

func pointInRect(px, py, rx, ry, rw, rh float64) bool {
	return px >= rx && px <= rx+rw && py >= ry && py <= ry+rh
}

func clampInto(px, py, w, h int32, area Area) (x, y int32) {
	// A panel larger than area is pinned to its left/top edge.
	x = max(min(px, area.X+area.Width-w), area.X)
	y = max(min(py, area.Y+area.Height-h), area.Y)
	return x, y
}

func intersect(a, b Area) Area {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.Width, b.X+b.Width), min(a.Y+a.Height, b.Y+b.Height)
	if x1 <= x0 || y1 <= y0 {
		// No overlap: fall back to a.
		return a
	}
	return Area{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func cardBounds(game platform.Rect) Area {
	// The whole game window, docks' strips included (like the fullscreen game itself).
	return Area{X: game.X, Y: game.Y, Width: int32(game.Width), Height: int32(game.Height)}
}

func physical(v, scale float64) int32 { return int32(math.Round(v * scale)) }
