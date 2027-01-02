package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/gamelog"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Window is one web view window as the flow uses it. The shell implements it over Wails.
// Positions and sizes are physical pixels unless the method says logical.
type Window interface {
	Show()
	Hide()
	Focus()
	IsVisible() bool
	IsFocused() bool
	// ScaleFactor is physical pixels per logical pixel on the window's monitor.
	ScaleFactor() float64
	Bounds() (x, y, w, h int32)
	SetPosition(x, y int32)
	SetSize(w, h int32)
	// SetLogicalBounds places the window in logical units (macOS points).
	SetLogicalBounds(x, y, w, h float64)
	SetLogicalSize(w, h float64)
	SetZoom(zoom float64)
	ExecJS(js string)
	SetAlwaysOnTop(on bool)
	SetFrameless(frameless bool)
	SetSkipTaskbar(skip bool)
	Center()
}

// Desktop is everything the flow needs from the windowing side: the windows, the cursor,
// monitors, events to the web views, the browser, and the per-OS window styling.
type Desktop interface {
	Overlay() Window
	Settings() Window
	// Notice is the ready notice shown over the game window when Divvy finds it.
	Notice() Window
	// CursorPosition is the cursor in physical px.
	CursorPosition() (x, y float64, ok bool)
	// MonitorAt is the monitor under a point (physical px), else the primary monitor.
	MonitorAt(x, y float64) (Area, bool)
	Emit(event string, payload any)
	OpenURL(url string) error
	// BringToFront stacks w above the game (gameID, when tracked) and optionally focuses it,
	// bypassing focus-stealing prevention where the platform allows it.
	BringToFront(w Window, gameID *uint64, focus bool) error
	// ShowInactive shows w without taking keyboard focus from the game.
	ShowInactive(w Window)
	// DetachFromGame drops w's link to the game window (see BringToFront), once it is gone.
	DetachFromGame(w Window)
	// RefocusGame hands keyboard focus back to the game after the panel closes.
	RefocusGame(gameID *uint64)
	// RoundWindow gives w rounded corners (radius in physical px); width 0 removes the shape.
	RoundWindow(w Window, width, height, radius int32)
	SetFullscreen(w Window, on bool)
	// MoveDirect moves w without the toolkit's "already there" shortcut (X11).
	MoveDirect(w Window, x, y int32) error
	// CoverOutput stretches a layer-shell window over its whole output, taking the keyboard as
	// keyboard says, or puts it back against its edge, and reports whether w now covers its
	// output (Wayland-native).
	CoverOutput(w Window, on bool, keyboard platform.KeyboardMode) bool
	// SetInputRegion limits a covering window's pointer input to a rectangle (logical px); a zero
	// rectangle gives it the whole window (Wayland-native).
	SetInputRegion(w Window, rect platform.Rect)
	// SetUtility makes w a utility window, which tiling window managers float, or a normal one;
	// it applies the next time w is shown (X11).
	SetUtility(w Window, on bool)
	// MoveToOutput puts a layer-shell window on the output at (x, y), logical px
	// (Wayland-native).
	MoveToOutput(w Window, x, y int32)
	// AnchorLayer anchors a layer-shell window to an output edge (Wayland-native).
	AnchorLayer(w Window, right bool, top, side int32) error
	RelabelTray(language string)
}

// silentError is a price check that ends without an item, which the overlay does not pop up
// for.
type silentError struct {
	kind ipc.Kind
	msg  string
}

var _ ipc.KindedError = silentError{}

func (e silentError) Error() string { return e.msg }

// IPCKind is the frontend error kind.
func (e silentError) IPCKind() ipc.Kind { return e.kind }

// Price checks that end without an item.
var (
	// Another flow is running, or the press was debounced.
	errBusy       = silentError{ipc.KindBusy, "a price check is already running"}
	errNotFocused = silentError{ipc.KindNoItem, "game window is not focused"}
	// The cursor was over nothing, or over something that copies as plain text.
	errNothingCopied = silentError{ipc.KindNoItem, "no item under the cursor"}
)

func isSilentFailure(err error) bool {
	_, ok := errors.AsType[silentError](err)
	return ok
}

func copyError(err error) error {
	// Nothing arriving, or text that is not an item, means there was no item under the cursor,
	// so the panel stays closed. Real backend failures still show.
	if errors.Is(err, platform.ErrTimeout) || errors.Is(err, platform.ErrNoItemText) {
		return errNothingCopied
	}
	return err
}

// Flow is the orchestration between platform, core, trade and the windows.
type Flow struct {
	// ctx is the app's lifetime: the flow's background work stops when it is done.
	ctx context.Context
	st  *State
	d   Desktop
	// noticeGen counts ready notices and dismissals, so a notice's hide timer leaves a newer
	// one alone.
	noticeGen atomic.Uint64
}

// NewFlow wires the flow to state and the desktop. Background work (focus guards, macros,
// price checks started without a caller) runs until ctx is done.
func NewFlow(ctx context.Context, st *State, d Desktop) *Flow {
	return &Flow{ctx: ctx, st: st, d: d}
}

// State is the app state the flow runs on.
func (f *Flow) State() *State { return f.st }

func (f *Flow) emit(event string, payload any) { f.d.Emit(event, payload) }

// sleep reports false, early, when the app is shutting down.
func (f *Flow) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-f.ctx.Done():
		return false
	}
}

// WhenIdle runs fn once neither a price panel nor the settings are shown (at once if neither
// is), unless the flow stops first.
func (f *Flow) WhenIdle(fn func()) {
	f.goSafe("wait for Divvy to be idle", func() {
		for f.st.overlayVisible.Load() || f.d.Settings().IsVisible() {
			if !f.sleep(overlayIdlePoll) {
				return
			}
		}
		fn()
	})
}

func (f *Flow) goSafe(what string, fn func()) {
	go func() {
		defer f.recoverPanic(what)
		fn()
	}()
}

func (f *Flow) recoverPanic(what string) {
	// Must be deferred directly, or recover does not stop the panic.
	if r := recover(); r != nil {
		f.st.RecordError(what+" panicked", fmt.Errorf("%v", r))
	}
}

func mayCopy(windowTracking bool, gameFocused func() bool) bool {
	// With window tracking, only the focused game window may get the copy keystroke (otherwise,
	// e.g. a terminal would receive Ctrl+C). gameFocused is only called with tracking.
	return !windowTracking || gameFocused()
}

// MustShowSettings reports whether settings must be shown at startup: only when the user would
// otherwise have no way in, neither a tray icon nor a registered hotkey. With either one the
// app is reachable (missing hotkeys are explained by first-run onboarding and the diagnostics
// page, and `divvy --trigger` works).
func MustShowSettings(trayOK, hotkeysOK bool) bool { return !trayOK && !hotkeysOK }

// handleItemText parses text, remembers it, emits `item-copied` and shows the overlay.
func (f *Flow) handleItemText(text string, pinned bool) (*core.ParsedItem, core.FilterSet, error) {
	return f.showItem(text, pinned, pricesOnly)
}

var (
	pricesOnly = []config.SummarySection{config.SectionPriceCheck}
	buildOnly  = []config.SummarySection{config.SectionCompareBuild}
)

// summarySections are the parts the item summary shows for an item of this class: the prices when
// none of the chosen ones apply.
func summarySections(s *config.Settings, class core.ItemClassKind) []config.SummarySection {
	sections := slices.DeleteFunc(slices.Clone(s.Summary.Sections), func(section config.SummarySection) bool {
		return section == config.SectionCompareBuild && (!s.Pob.Enabled || !slices.Contains(s.Pob.Classes, class))
	})
	if len(sections) == 0 {
		return pricesOnly
	}
	return sections
}

// showItem shows the given sections, or for nil the item summary.
func (f *Flow) showItem(text string, pinned bool, sections []config.SummarySection) (*core.ParsedItem, core.FilterSet, error) {
	st := f.st
	settings := st.Settings()
	opts := queryOptions(&settings, st.league())
	gameData := st.waitData()
	// A non-English client's item text is translated to English first; everything after
	// (parsing, matching, trade search, exports) works on the English text.
	var catalog core.Catalog
	if gameData != nil {
		catalog = gameData
		if t, ok := gameData.Translate(text); ok {
			slog.Info("item text translated", "language", t.Language)
			text = t.Text
		}
	}
	item, filters, err := processItemText(text, catalog, &opts)
	if err != nil {
		st.RecordError("item text", err)
		return nil, core.FilterSet{}, err
	}
	if settings.Trade.RememberFilters {
		st.applyFilterMemory(&filters)
	}
	if sections == nil {
		sections = summarySections(&settings, item.Class.Kind)
	}
	st.setLastItem(copiedItem{item: *item, filters: filters, text: text, sections: sections})
	f.setPinned(pinned)
	f.showOverlay()
	f.emit(ipc.EventItemCopied, ipc.ItemCopied{Item: *item, Filters: filters, Pinned: pinned, Sections: sections})
	return item, filters, nil
}

func (f *Flow) runPriceCheck(ctx context.Context, pinned bool) (*core.ParsedItem, core.FilterSet, error) {
	return f.copyItem(ctx, pinned, pricesOnly)
}

func (f *Flow) copyItem(ctx context.Context, pinned bool, sections []config.SummarySection) (*core.ParsedItem, core.FilterSet, error) {
	st := f.st
	// One copy at a time: an overlapping run would capture the other's item text as the
	// "previous" clipboard and restore it. The permit is held until the copy has finished.
	permit, ok := st.gate.tryBegin(time.Now())
	if !ok {
		return nil, core.FilterSet{}, errBusy
	}
	defer permit.release()
	p := st.platform
	if p == nil {
		return nil, core.FilterSet{}, ipc.NewError(ipc.KindPlatform, "no platform backend available")
	}
	if !mayCopy(p.Capabilities.WindowTracking, p.WindowTracker.IsGameFocused) {
		return nil, core.FilterSet{}, errNotFocused
	}
	opts := platform.DefaultCopyOptions()
	opts.Advanced = st.Settings().Hotkeys.AdvancedCopy
	text, err := platform.CopyItemText(p.InputSimulator, p.Clipboard, opts)
	if err != nil {
		e := copyError(err)
		// Nothing under the cursor is a normal outcome, not an error worth keeping.
		if isSilentFailure(e) {
			slog.Debug("price check: nothing copied", "err", err)
		} else {
			st.RecordError("copy item", err)
		}
		return nil, core.FilterSet{}, e
	}
	if err := ctx.Err(); err != nil {
		return nil, core.FilterSet{}, err
	}
	return f.showItem(text, pinned, sections)
}

// Trigger shows the item summary without waiting (hotkey, signal, tray, test hook).
func (f *Flow) Trigger(pinned bool) { f.trigger(pinned, nil) }

func (f *Flow) trigger(pinned bool, sections []config.SummarySection) {
	f.goSafe("price check", func() {
		_, _, err := f.copyItem(f.ctx, pinned, sections)
		switch {
		case err == nil:
			return
		case isSilentFailure(err) || f.ctx.Err() != nil:
			slog.Debug("price check skipped", "err", err)
			return
		}
		// Surface copy/parse failures in the overlay instead of failing silently.
		f.setPinned(pinned)
		f.showOverlay()
		f.emit(ipc.EventPriceFailed, ipc.PriceFailed{Error: *ipc.From(err)})
	})
}

// Gives the game time to see a clipboard change, or to read a paste before the next change.
const clipboardSettle = 40 * time.Millisecond

func (f *Flow) runMacro(steps func() ([]macroStep, error)) {
	f.goSafe("macro", func() {
		st := f.st
		p := st.platform
		if p == nil || !mayCopy(p.Capabilities.WindowTracking, p.WindowTracker.IsGameFocused) {
			return
		}
		// steps runs here, off the caller's goroutine, because it may read the game log.
		list, err := steps()
		if err != nil {
			st.RecordError("chat command", err)
			return
		}
		st.macroMu.Lock()
		defer st.macroMu.Unlock()
		previous, hadText, _ := p.Clipboard.Text()
		setText := func(text string) error {
			if err := p.Clipboard.SetText(text); err != nil {
				return err
			}
			f.sleep(clipboardSettle)
			return f.ctx.Err()
		}
		// The first text goes on the clipboard before any key, so the chat box is not left open
		// while the clipboard changes.
		firstPaste := slices.IndexFunc(list, func(s macroStep) bool { return s.paste })
		pasted := firstPaste >= 0
		if pasted {
			err = setText(list[firstPaste].text)
		}
		for i, step := range list {
			if err == nil && step.paste && i != firstPaste {
				f.sleep(clipboardSettle)
				err = setText(step.text)
			}
			if err == nil {
				chord := step.chord
				if step.paste {
					chord = platform.NewChord("KeyV", platform.Ctrl)
				}
				err = p.InputSimulator.SendChord(chord)
			}
			if err != nil {
				if f.ctx.Err() == nil {
					st.RecordError("chat command / stash search", err)
				}
				break
			}
		}
		if !pasted {
			return
		}
		f.sleep(150 * time.Millisecond)
		var restoreErr error
		switch {
		case hadText:
			restoreErr = p.Clipboard.SetText(previous)
		case !p.Clipboard.HasNonText():
			restoreErr = p.Clipboard.Clear()
		}
		if restoreErr != nil {
			st.RecordError("restore clipboard", restoreErr)
		}
	})
}

func (f *Flow) chatMacro(text string, send bool) ([]macroStep, error) {
	wantLast, wantArea := chatPlaceholders(text)
	var ctx chatContext
	if wantLast || wantArea {
		settings := f.st.Settings()
		if path, ok := gamelog.Resolve(settings.Chat.GameLog); ok {
			vars, err := gamelog.Read(path, wantLast, wantArea)
			if err != nil {
				slog.Warn("read game log", "path", path, "err", err)
			}
			ctx = chatContext{last: vars.LastWhisper, area: vars.Area}
		}
	}
	return chatSteps(text, send, ctx)
}

// The panel takes focus in both modes; pinning only disables auto-hide and Esc-to-close.
func (f *Flow) setPinned(pinned bool) { f.st.pinned.Store(pinned) }

func (f *Flow) emitOverlayState() {
	f.emit(ipc.EventOverlayState, ipc.OverlayState{Visible: f.st.overlayVisible.Load(), Pinned: f.st.pinned.Load()})
}

// ApplyPanelScale zooms the price panel's web view (the `overlay.scale` setting); window sizes
// follow it when the panel is laid out and resized.
func (f *Flow) ApplyPanelScale(scale float64) { f.d.Overlay().SetZoom(scale) }

func (f *Flow) openTrade(rawURL string) error {
	override, _ := envOverride("DIVVY_TRADE_BASE_URL")
	u, ok := tradeURL(rawURL, override)
	if !ok {
		return ipc.Errorf(ipc.KindInternal, "refusing to open non-trade url %s", rawURL)
	}
	if err := f.d.OpenURL(u); err != nil {
		return ipc.Errorf(ipc.KindInternal, "%w", err)
	}
	return nil
}

// macPoints reports whether tracker rects are logical points (macOS) rather than physical px.
var macPoints = runtime.GOOS == "darwin"
