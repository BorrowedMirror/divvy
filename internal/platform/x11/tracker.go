package x11

import (
	"slices"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// watched says which events should trigger a rescan.
type watched struct {
	root      xproto.Window
	rootAtoms [2]xproto.Atom
	game      xproto.Window // 0 = none
	gameAtoms [3]xproto.Atom
}

func (w *watched) relevant(ev xgb.Event) bool {
	switch e := ev.(type) {
	case xproto.PropertyNotifyEvent:
		// Only for the atoms we read (not e.g. _NET_WM_USER_TIME, which changes on every
		// keypress in the game).
		if e.Window == w.root {
			return slices.Contains(w.rootAtoms[:], e.Atom)
		}
		return w.game != 0 && e.Window == w.game && slices.Contains(w.gameAtoms[:], e.Atom)
	case xproto.ConfigureNotifyEvent, xproto.MapNotifyEvent, xproto.UnmapNotifyEvent,
		xproto.DestroyNotifyEvent, xproto.ReparentNotifyEvent:
		return true
	}
	return false
}
