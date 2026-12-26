package app

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/data"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/trade"
)

// Recorded errors kept for the diagnostics page.
const maxErrors = 50

type copiedItem struct {
	item     core.ParsedItem
	filters  core.FilterSet
	text     string                  // the item text exactly as the game copied it
	sections []config.SummarySection // what the overlay shows for it
}

// cursorX, cursorY and card are physical px.
type dragOrigin struct {
	cursorX, cursorY float64
	card             point
	// left, top is the card's place in a Wayland-native covering window (CSS px).
	left, top float64
}

// cardBox is in CSS px of a covering window, as the web view draws it.
type cardBox struct {
	x, y, width, height float64
}

// StateOptions configure [NewState].
type StateOptions struct {
	// Paths are the settings, cache and log locations; nil when there is no settings
	// directory (nothing is saved then).
	Paths    *config.Paths
	Settings config.Settings
	// Platform is the platform backend; nil when it is unavailable.
	Platform *platform.Platform
	Backend  platform.BackendKind
	// GameData decodes the bundled game data (data.Bundled); it is called once.
	GameData func() (*data.GameData, error)
	// LogPath is the open log file, for diagnostics ("" when there is none).
	LogPath string
}

// State is the long-lived app state shared by the commands, the hotkey loop, the tray and the
// test hook. It is safe for concurrent use.
type State struct {
	paths    *config.Paths
	platform *platform.Platform
	backend  platform.BackendKind
	logPath  string

	settingsMu sync.RWMutex
	settings   config.Settings

	gameData func() (*data.GameData, error) // decodes once, then returns the cached result
	decoded  atomic.Bool                    // gameData has returned

	sourcesMu sync.RWMutex
	sources   *priceSources

	filterSaveMu sync.Mutex // orders filter memory saves and clears

	mu           sync.Mutex // guards the fields below
	last         *copiedItem
	lastPrice    *core.PriceSummary
	leagues      []trade.League
	errors       []string
	filters      filterMemory
	lastPosition *point // where the user last dropped the card, for `Position: Last`
	positionsMu  sync.Mutex
	drag         *dragOrigin
	box          cardBox
	// spot is where the card was last dragged to in a Wayland-native covering window (CSS px);
	// moved reports whether it was.
	spot          [2]float64
	spotMoved     bool
	overlayLayout ipc.OverlayLayout
	card          point   // card position on screen (physical px)
	cardHeight    float64 // last measured card height (logical px)
	cardCSSWidth  float64 // 420, or wider with results beside the filters

	pinned          atomic.Bool
	overlayVisible  atomic.Bool
	settingsOverlay atomic.Bool // settings shown as an overlay covering the game window
	panelDimmed     atomic.Bool // the panel's backdrop dims the game
	cardMoved       atomic.Bool // the user dragged the card since it was last shown
	resizingCard    atomic.Bool // the user is resizing the card by its grip
	showSeq         atomic.Uint64
	followFocus     atomic.Bool // hotkeys are grabbed only while the game has focus
	pobDetected     atomic.Bool // PoB Redux comparing is on and its MCP server is listening

	macroMu sync.Mutex // serialises chat commands and stash searches (they borrow the clipboard)
	applyMu sync.Mutex // held for a whole settings apply or hotkey (re)registration
	gate    *flowGate  // serialises copy flows (hotkey, signal, tray, test hook, IPC)
}

// NewState builds the state and the price sources for its settings.
func NewState(opts StateOptions) (*State, error) {
	sources, err := newPriceSources(&opts.Settings)
	if err != nil {
		return nil, err
	}
	gameData := opts.GameData
	if gameData == nil {
		gameData = func() (*data.GameData, error) { return nil, errors.New("no game data") }
	}
	st := &State{
		paths:        opts.Paths,
		platform:     opts.Platform,
		backend:      opts.Backend,
		logPath:      opts.LogPath,
		settings:     opts.Settings,
		gameData:     sync.OnceValues(gameData),
		sources:      sources,
		cardHeight:   cardHeight,
		cardCSSWidth: float64(opts.Settings.Overlay.Width),
		gate:         &flowGate{debounce: flowGateDebounce},
	}
	if p := opts.Paths; p != nil {
		saved := loadPositions(filepath.Join(p.CacheDir, positionFile))
		st.lastPosition = saved.screen
		if saved.wayland != nil {
			st.spot, st.spotMoved = *saved.wayland, true
		}
		st.filters = loadFilterMemory(filepath.Join(p.CacheDir, filterMemoryFile))
	}
	return st, nil
}

// Settings returns a copy of the current settings.
func (s *State) Settings() config.Settings {
	s.settingsMu.RLock()
	defer s.settingsMu.RUnlock()
	return s.settings.Clone()
}

func (s *State) setSettings(next config.Settings) {
	s.settingsMu.Lock()
	s.settings = next
	s.settingsMu.Unlock()
}

func (s *State) priceSources() *priceSources {
	s.sourcesMu.RLock()
	defer s.sourcesMu.RUnlock()
	return s.sources
}

func (s *State) setPriceSources(next *priceSources) {
	s.sourcesMu.Lock()
	s.sources = next
	s.sourcesMu.Unlock()
}

// Capabilities is what the platform backend can do here.
func (s *State) Capabilities() platform.Capabilities {
	if s.platform == nil {
		return platform.Capabilities{}
	}
	return s.platform.Capabilities
}

func (s *State) capabilitiesWithNotes() platform.Capabilities {
	caps := s.Capabilities()
	caps.Notes = append([]string{}, caps.Notes...)
	// Problems the hotkey host found after registration.
	if s.platform != nil && s.platform.Hotkeys != nil {
		caps.Notes = append(caps.Notes, s.platform.Hotkeys.Notes()...)
		if l, ok := s.platform.Hotkeys.(platform.LiveCapabilities); ok {
			caps = l.LiveCapabilities(caps)
		}
	}
	return caps
}

// RecordError logs what failed (msg) and why (err, may be nil) and keeps it for the
// diagnostics page (the last 50).
func (s *State) RecordError(msg string, err error) {
	if err != nil {
		slog.Warn(msg, "err", err) //nolint:sloglint // callers pass a constant message
		msg += ": " + err.Error()
	} else {
		slog.Warn(msg) //nolint:sloglint // callers pass a constant message
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.errors) == maxErrors {
		s.errors = s.errors[1:]
	}
	s.errors = append(s.errors, msg)
}

func (s *State) recentErrors() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.errors...)
}

func (s *State) league() string {
	settings := s.Settings()
	s.mu.Lock()
	leagues := s.leagues
	s.mu.Unlock()
	return resolveLeague(&settings, leagues)
}

func (s *State) setLeagues(leagues []trade.League) {
	s.mu.Lock()
	s.leagues = leagues
	s.mu.Unlock()
}

func (s *State) data() *data.GameData {
	// Never blocks (for diagnostics): nil until decoding has finished.
	if !s.decoded.Load() {
		return nil
	}
	return s.waitData()
}

func (s *State) waitData() *data.GameData {
	d, err := s.gameData()
	s.decoded.Store(true)
	if err != nil {
		return nil
	}
	return d
}

// DecodeData starts decoding the game data in the background (startup).
func (s *State) DecodeData() {
	go func() {
		if _, err := s.gameData(); err != nil {
			s.RecordError("game data unavailable", err)
		}
		s.decoded.Store(true)
	}()
}

func (s *State) dataVersion() *string {
	d := s.data()
	if d == nil {
		return nil
	}
	m := d.Manifest
	if m.GameVersion != nil && strings.TrimSpace(*m.GameVersion) != "" {
		return new(*m.GameVersion)
	}
	return new(m.GeneratedAt)
}

func (s *State) lastItem() (copiedItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		return copiedItem{}, false
	}
	return *s.last, true
}

func (s *State) setLastItem(item copiedItem) {
	s.mu.Lock()
	s.last = &item
	s.mu.Unlock()
}

func (s *State) lastItemText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		return ""
	}
	return s.last.text
}

func (s *State) setLastPrice(p core.PriceSummary) {
	s.mu.Lock()
	s.lastPrice = &p
	s.mu.Unlock()
}

func (s *State) lastPriceSummary() *core.PriceSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastPrice == nil {
		return nil
	}
	p := *s.lastPrice
	return &p
}

func (s *State) lastTradeURL() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastPrice == nil || s.lastPrice.TradeURL == nil {
		return "", false
	}
	return *s.lastPrice.TradeURL, true
}

func (s *State) rememberFilters(filters *core.FilterSet) {
	if s.paths == nil {
		return
	}
	s.filterSaveMu.Lock()
	defer s.filterSaveMu.Unlock()
	s.mu.Lock()
	changed := s.filters.record(filters)
	var b []byte
	var err error
	if changed {
		b, err = s.filters.marshal()
	}
	s.mu.Unlock()
	if !changed {
		return
	}
	if err == nil {
		err = writeFileAtomic(filepath.Join(s.paths.CacheDir, filterMemoryFile), b)
	}
	if err != nil {
		// Best effort: a failed save only loses the choices.
		s.RecordError("save remembered filters", err)
	}
}

func (s *State) applyFilterMemory(filters *core.FilterSet) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.filters.apply(filters)
}

func (s *State) clearFilterMemory() error {
	s.filterSaveMu.Lock()
	defer s.filterSaveMu.Unlock()
	s.mu.Lock()
	s.filters = filterMemory{}
	s.mu.Unlock()
	if s.paths == nil {
		return nil
	}
	err := os.Remove(filepath.Join(s.paths.CacheDir, filterMemoryFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ipc.Errorf(ipc.KindConfig, "%w", err)
	}
	return nil
}

func (s *State) layout() ipc.OverlayLayout {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.overlayLayout
}

func (s *State) setLayout(l ipc.OverlayLayout) {
	s.mu.Lock()
	s.overlayLayout = l
	s.mu.Unlock()
}

func (s *State) cardPosition() (point, float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.card, s.cardHeight // physical px, logical px
}

func (s *State) setCardPosition(p point) {
	s.mu.Lock()
	s.card = p
	s.mu.Unlock()
}

func (s *State) setCardSize(height, cssWidth float64) {
	// height is logical px.
	s.mu.Lock()
	s.cardHeight, s.cardCSSWidth = height, cssWidth
	s.mu.Unlock()
}

func (s *State) cardWidthCSS() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cardCSSWidth
}

func (s *State) droppedPosition() (point, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastPosition == nil {
		return point{}, false
	}
	return *s.lastPosition, true
}

func (s *State) setDroppedPosition(p point) {
	s.mu.Lock()
	s.lastPosition = &p
	s.mu.Unlock()
	s.savePositions()
}

func (s *State) savePositions() {
	if s.paths == nil {
		return
	}
	// Held from the snapshot to the write, so an older snapshot is never written last.
	s.positionsMu.Lock()
	defer s.positionsMu.Unlock()
	s.mu.Lock()
	p := panelPositions{screen: s.lastPosition}
	if s.spotMoved {
		p.wayland = &[2]float64{s.spot[0], s.spot[1]}
	}
	s.mu.Unlock()
	if err := savePositions(filepath.Join(s.paths.CacheDir, positionFile), p); err != nil {
		s.RecordError("save panel position", err)
	}
}

func (s *State) beginDrag(o dragOrigin) {
	s.mu.Lock()
	s.drag = &o
	s.mu.Unlock()
}

func (s *State) dragStart() (dragOrigin, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drag == nil {
		return dragOrigin{}, false
	}
	return *s.drag, true
}

func (s *State) cardBox() cardBox {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.box
}

func (s *State) setCardBox(b cardBox) {
	s.mu.Lock()
	s.box = b
	s.mu.Unlock()
}

func (s *State) cardSpot() (x, y float64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spot[0], s.spot[1], s.spotMoved
}

func (s *State) setCardSpot(x, y float64) {
	s.mu.Lock()
	s.spot, s.spotMoved = [2]float64{x, y}, true
	s.mu.Unlock()
}

func (s *State) endDrag() {
	s.mu.Lock()
	s.drag = nil
	s.mu.Unlock()
}

func (s *State) dragging() bool {
	_, ok := s.dragStart()
	return ok
}
