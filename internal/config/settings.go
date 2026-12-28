package config

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/pob"
)

// SettingsVersion is the current schema version. Increment it and add a step to
// [migrations] on any breaking change.
const SettingsVersion uint32 = 3

// MaxMacros is the most chat commands / stash searches that can be configured.
const MaxMacros = 20

// Every field carries the same `json` and `koanf` name: the JSON goes to the frontend, the
// koanf name is the TOML key.

// Settings is the whole settings document. Sections and fields missing from a document
// take their defaults ([DefaultSettings]).
type Settings struct {
	Version  uint32           `json:"version" koanf:"version"`
	League   LeagueSettings   `json:"league" koanf:"league"`
	Hotkeys  HotkeySettings   `json:"hotkeys" koanf:"hotkeys"`
	Trade    TradeSettings    `json:"trade" koanf:"trade"`
	Overlay  OverlaySettings  `json:"overlay" koanf:"overlay"`
	Waystone WaystoneSettings `json:"waystone" koanf:"waystone"`
	Chat     ChatSettings     `json:"chat" koanf:"chat"`
	Stash    StashSettings    `json:"stash" koanf:"stash"`
	Summary  SummarySettings  `json:"summary" koanf:"summary"`
	Pob      PobSettings      `json:"pob" koanf:"pob"`
	UI       UISettings       `json:"ui" koanf:"ui"`
	Platform PlatformSettings `json:"platform" koanf:"platform"`
}

// LeagueSettings picks the trade league.
type LeagueSettings struct {
	// AutoDetect picks the current softcore trade league automatically.
	AutoDetect bool `json:"auto_detect" koanf:"auto_detect"`
	// League is the league id used when AutoDetect is false (or as last-known value).
	League *string `json:"league" koanf:"league,omitempty"`
}

// HotkeySettings are the global hotkeys.
type HotkeySettings struct {
	// ItemSummary shows the parts of [SummarySettings] in one panel.
	ItemSummary platform.Chord `json:"item_summary" koanf:"item_summary"`
	PriceCheck  platform.Chord `json:"price_check" koanf:"price_check"`
	// CompareBuild compares an item with the build open in PoB Redux, without a price check. It and
	// its pinned variant are only registered while [PobSettings] are enabled.
	CompareBuild platform.Chord `json:"compare_build" koanf:"compare_build"`
	// The pinned variants open a panel that does not close by itself. Nil follows PinnedModifier, see
	// [HotkeySettings.PinnedChord].
	ItemSummaryPinned  *platform.Chord `json:"item_summary_pinned" koanf:"item_summary_pinned,omitempty"`
	PriceCheckPinned   *platform.Chord `json:"price_check_pinned" koanf:"price_check_pinned,omitempty"`
	CompareBuildPinned *platform.Chord `json:"compare_build_pinned" koanf:"compare_build_pinned,omitempty"`
	// PinnedModifier is held with a hotkey to open its panel pinned.
	PinnedModifier PinnedModifier `json:"pinned_modifier" koanf:"pinned_modifier"`
	OpenSettings   platform.Chord `json:"open_settings" koanf:"open_settings"`
	// OpenTrade opens the last price check's search on the trade site (unset by default).
	OpenTrade platform.Chord `json:"open_trade" koanf:"open_trade"`
	// AdvancedCopy uses Ctrl+Alt+C (advanced item text with tiers) instead of Ctrl+C.
	AdvancedCopy bool `json:"advanced_copy" koanf:"advanced_copy"`
}

// PinnedModifier is the key that turns a hotkey into its pinned variant.
type PinnedModifier string

// PinnedModifier values.
const (
	PinnedOff   PinnedModifier = "off"
	PinnedAlt   PinnedModifier = "alt"
	PinnedShift PinnedModifier = "shift"
)

// PinnedChord is the chord of a pinned variant: its own one, or without one the hotkey it belongs to
// with PinnedModifier added. It is unbound when that hotkey is, or already uses the modifier, and
// never Alt+F4.
func (h *HotkeySettings) PinnedChord(own *platform.Chord, hotkey platform.Chord) platform.Chord {
	if own != nil {
		return *own
	}
	mod := platform.KeyModifier(h.PinnedModifier)
	if h.PinnedModifier == PinnedOff || hotkey.IsUnbound() || slices.Contains(hotkey.Modifiers, mod) ||
		(mod == platform.Alt && len(hotkey.Modifiers) == 0 && hotkey.Key == "F4") {
		return platform.UnboundChord()
	}
	return platform.Chord{Modifiers: append(slices.Clone(hotkey.Modifiers), mod), Key: hotkey.Key}
}

// OwnPinnedChord is what to store for a pinned variant set to chord: nil, so that it follows
// PinnedModifier, when that gives the same chord.
func (h *HotkeySettings) OwnPinnedChord(chord, hotkey platform.Chord) *platform.Chord {
	if !chord.IsUnbound() && chordKey(chord) == chordKey(h.PinnedChord(nil, hotkey)) {
		return nil
	}
	return &chord
}

// TradeSettings configure trade-site searches.
type TradeSettings struct {
	Source core.PriceSourceKind `json:"source" koanf:"source"`
	// Sellers is the default seller filter for new searches: instant buyout, online, or any
	// (default).
	Sellers        core.OnlineStatus `json:"sellers" koanf:"sellers"`
	WidenPct       float64           `json:"widen_pct" koanf:"widen_pct"`
	EnableAllStats bool              `json:"enable_all_stats" koanf:"enable_all_stats"`
	// ListingCount is the listings fetched per trade-site search (10 to 100, in steps of 10).
	ListingCount uint32 `json:"listing_count" koanf:"listing_count"`
	// ConvertPrices fetches currency rates (from poe2scout) to compare listings in other
	// currencies and show each price's divine or exalted equivalent.
	ConvertPrices bool `json:"convert_prices" koanf:"convert_prices"`
	// RememberFilters starts each item with the stats the user last had on or off for its
	// category.
	RememberFilters bool `json:"remember_filters" koanf:"remember_filters"`
	// Contact is an optional e-mail appended to the User-Agent, as GGG requests.
	Contact *string `json:"contact" koanf:"contact,omitempty"`
	// POESESSID is an optional session cookie; stored in plain text, so off by default.
	POESESSID *string `json:"poesessid" koanf:"poesessid,omitempty"`
}

// OverlaySettings configure the price panel.
type OverlaySettings struct {
	// AutoHideMS auto-hides after the mouse leaves (ms); pinned panels ignore this.
	AutoHideMS uint32      `json:"auto_hide_ms" koanf:"auto_hide_ms"`
	Opacity    float64     `json:"opacity" koanf:"opacity"`
	Side       OverlaySide `json:"side" koanf:"side"`
	// GroupBySeller shows one row per seller (their cheapest listing, with a count).
	GroupBySeller bool `json:"group_by_seller" koanf:"group_by_seller"`
	// ListingColumns are the listing table columns after the price, in order.
	ListingColumns []ListingColumn `json:"listing_columns" koanf:"listing_columns"`
	// Scale is the size of the price panel (0.75 to 1.5; 1 = normal).
	Scale float64 `json:"scale" koanf:"scale"`
	// Width is the width of the price panel's column in CSS px, before [OverlaySettings.Scale]
	// ([PanelWidthMin] to [PanelWidthMax]). Results beside the filters make two columns.
	Width uint32 `json:"width" koanf:"width"`
	// MaxHeight caps the price panel's height in CSS px, before [OverlaySettings.Scale]; taller
	// content scrolls inside it. 0 fits it to the screen, else [PanelMaxHeightMin] to
	// [PanelMaxHeightMax].
	MaxHeight uint32 `json:"max_height" koanf:"max_height"`
	// BackdropDim is how dark the backdrop behind the unpinned panel is (0 = none, 0.9 =
	// nearly black).
	BackdropDim float64 `json:"backdrop_dim" koanf:"backdrop_dim"`
	// ClosePinnedOnGameFocus closes a pinned panel as soon as the game window gets focus
	// again.
	ClosePinnedOnGameFocus bool `json:"close_pinned_on_game_focus" koanf:"close_pinned_on_game_focus"`
	// ReadyNotice briefly shows a "ready" notice over the game window when Divvy finds it.
	ReadyNotice bool `json:"ready_notice" koanf:"ready_notice"`
	// Links says which lookup links the panel shows under the item name.
	Links LinkSettings `json:"links" koanf:"links"`
	// Results says where prices and listings go: above or below the filters, or in a column
	// beside them.
	Results ResultsLayout `json:"results" koanf:"results"`
	// ResultsOverflow moves the results into a column beside the filters for items with many
	// stats, where the stacked panel would need scrolling. It applies only when Results is
	// above or below.
	ResultsOverflow ResultsOverflow `json:"results_overflow" koanf:"results_overflow"`
}

// ResultsLayout is the placement of the results (prices and listings) in the price panel.
type ResultsLayout string

// ResultsLayout values.
const (
	// ResultsAbove is over the filters (one narrow column).
	ResultsAbove ResultsLayout = "above"
	// ResultsBelow is under the Search button (one narrow column).
	ResultsBelow ResultsLayout = "below"
	// ResultsLeft is a column to the left of the filters.
	ResultsLeft ResultsLayout = "left"
	// ResultsRight is a column to the right of the filters.
	ResultsRight ResultsLayout = "right"
)

// ResultsOverflow is where the results go for items with many stats when [ResultsLayout]
// stacks them above or below the filters.
type ResultsOverflow string

// ResultsOverflow values.
const (
	// OverflowNone keeps the results above or below the filters.
	OverflowNone ResultsOverflow = "none"
	// OverflowLeft moves them to a column left of the filters.
	OverflowLeft ResultsOverflow = "left"
	// OverflowRight moves them to a column right of the filters.
	OverflowRight ResultsOverflow = "right"
)

// LinkSettings are the lookup links shown in the price panel.
type LinkSettings struct {
	Poe2db       bool `json:"poe2db" koanf:"poe2db"`
	Wiki         bool `json:"wiki" koanf:"wiki"`
	CraftOfExile bool `json:"craft_of_exile" koanf:"craft_of_exile"`
}

// ListingColumn is an optional column of the listing table (the price column is always
// shown).
type ListingColumn string

// ListingColumn values.
const (
	ColumnSeller    ListingColumn = "seller"
	ColumnItemLevel ListingColumn = "item_level"
	ColumnStock     ListingColumn = "stock"
	ColumnListed    ListingColumn = "listed"
)

// Price panel size limits (CSS px, before [OverlaySettings.Scale]).
const (
	PanelWidthDefault = 420
	PanelWidthMin     = 360
	PanelWidthMax     = 960
	PanelMaxHeightMin = 200
	PanelMaxHeightMax = 4000
)

// OverlaySide is where the price panel opens.
type OverlaySide string

// OverlaySide values.
const (
	// SideCursor is beside the cursor, flipping when near the screen edge.
	SideCursor OverlaySide = "cursor"
	SideLeft   OverlaySide = "left"
	SideRight  OverlaySide = "right"
	// SideLast is where the user last dragged the panel (beside the cursor until it has been
	// moved).
	SideLast OverlaySide = "last"
)

// ChatCommand is a chat command sent with one hotkey: Enter, the text, and (with Send)
// Enter again. `@last` and `@area` are filled from the game log. A document that has a chat
// command must set all its fields.
type ChatCommand struct {
	Chord platform.Chord `json:"chord" koanf:"chord"`
	Text  string         `json:"text" koanf:"text"`
	// Send presses Enter after the text (off: leave it in the chat box, e.g. `@last `).
	Send bool `json:"send" koanf:"send"`
}

// ChatSettings are the chat command hotkeys.
type ChatSettings struct {
	Commands []ChatCommand `json:"commands" koanf:"commands"`
	// GameLog is the game's `Client.txt`, read for `@last` and `@area`. Empty: found
	// automatically.
	GameLog string `json:"game_log" koanf:"game_log"`
}

// StashSearch is a saved stash search: the hotkey fills the stash (or vendor) search box
// with Text. A document that has a stash search must set all its fields.
type StashSearch struct {
	Chord platform.Chord `json:"chord" koanf:"chord"`
	Text  string         `json:"text" koanf:"text"`
}

// StashSettings are the stash search hotkeys.
type StashSettings struct {
	Searches []StashSearch `json:"searches" koanf:"searches"`
	// CtrlScrollTabs makes Ctrl + mouse wheel over the game switch stash tabs (one arrow key
	// per wheel step).
	CtrlScrollTabs bool `json:"ctrl_scroll_tabs" koanf:"ctrl_scroll_tabs"`
}

// ModFlag is how a waystone mod is flagged in the panel.
type ModFlag string

// ModFlag values.
const (
	FlagDanger ModFlag = "danger"
	FlagWarn   ModFlag = "warn"
	FlagGood   ModFlag = "good"
)

// WaystoneSettings is the waystone mod check: flags per mod, keyed by the mod's template as
// the game copies it (rolled numbers as `#`, e.g. `Monsters fire # additional Projectiles`).
// Written with sorted keys.
type WaystoneSettings struct {
	Flags map[string]ModFlag `json:"flags" koanf:"flags"`
}

// DefaultDangerousWaystoneMods are the mods flagged dangerous out of the box (and by the
// "Common dangers" preset).
var DefaultDangerousWaystoneMods = []string{
	"Players have -#% to all maximum Resistances",
	"Players have #% less Recovery Rate of Life and Energy Shield",
	"Monsters fire # additional Projectiles",
}

// PobSettings compare items with the build open in PoB Redux.
type PobSettings struct {
	// Enabled lets Divvy read PoB Redux's access token and talk to its MCP server.
	Enabled bool   `json:"enabled" koanf:"enabled"`
	Port    uint16 `json:"port" koanf:"port"`
	// Classes are the item classes the item summary compares.
	Classes []core.ItemClassKind `json:"classes" koanf:"classes"`
	// BothSlots shows the stats for both slots of a ring or another item that fits two. Off, the
	// slot it improves less is one line.
	BothSlots bool `json:"both_slots" koanf:"both_slots"`
}

// SummarySettings choose what the item summary shows.
type SummarySettings struct {
	// Sections are shown from top to bottom.
	Sections []SummarySection `json:"sections" koanf:"sections"`
	// CompareListings adds how a listed item differs from the copied one to the card shown when
	// pointing at a listing.
	CompareListings bool `json:"compare_listings" koanf:"compare_listings"`
}

// SummarySection is one part of the item summary.
type SummarySection string

// SummarySection values.
const (
	SectionPriceCheck SummarySection = "price_check"
	// SectionCompareBuild is left out while [PobSettings] are off, and for item classes they do not
	// list.
	SectionCompareBuild SummarySection = "compare_build"
)

// UISettings are general app settings.
type UISettings struct {
	// Language is a BCP-47 tag, e.g. `en`.
	Language       string  `json:"language" koanf:"language"`
	Theme          Theme   `json:"theme" koanf:"theme"`
	Palette        Palette `json:"palette" koanf:"palette"`
	StartMinimised bool    `json:"start_minimised" koanf:"start_minimised"`
	// CheckUpdates checks for and offers app updates in the background (release builds with
	// an updater key only).
	CheckUpdates bool `json:"check_updates" koanf:"check_updates"`
	// OnboardingDone says first-run onboarding (permissions / platform notes) was completed
	// or dismissed.
	OnboardingDone bool `json:"onboarding_done" koanf:"onboarding_done"`
	// Autostart starts Divvy when the user logs in.
	Autostart bool `json:"autostart" koanf:"autostart"`
}

// Theme is the UI colour scheme.
type Theme string

// Theme values.
const (
	ThemeSystem Theme = "system"
	ThemeDark   Theme = "dark"
	ThemeLight  Theme = "light"
)

// Palette is the UI's colour palette, used in both the dark and the light theme.
type Palette string

// Palette values.
const (
	PaletteEmber    Palette = "ember"
	PaletteGraphite Palette = "graphite"
	PaletteAbyss    Palette = "abyss"
)

// PlatformSettings override OS integration.
type PlatformSettings struct {
	BackendOverride *platform.BackendKind `json:"backend_override" koanf:"backend_override,omitempty"`
}

// DefaultSettings returns the out-of-the-box settings.
func DefaultSettings() Settings {
	cmd := func(chord platform.Chord, text string) ChatCommand {
		return ChatCommand{Chord: chord, Text: text, Send: true}
	}
	flags := make(map[string]ModFlag, len(DefaultDangerousWaystoneMods))
	for _, m := range DefaultDangerousWaystoneMods {
		flags[m] = FlagDanger
	}
	return Settings{
		Version: SettingsVersion,
		League:  LeagueSettings{AutoDetect: true},
		Hotkeys: HotkeySettings{
			ItemSummary:    platform.NewChord("KeyD", platform.Ctrl),
			PriceCheck:     platform.NewChord("KeyP", platform.Ctrl),
			CompareBuild:   platform.NewChord("KeyB", platform.Ctrl),
			PinnedModifier: PinnedAlt,
			OpenSettings:   platform.NewChord("Space", platform.Ctrl),
			OpenTrade:      platform.UnboundChord(),
			AdvancedCopy:   true,
		},
		Trade: TradeSettings{
			Source:          core.SourceTrade,
			Sellers:         core.StatusAny,
			WidenPct:        10.0,
			ListingCount:    20,
			ConvertPrices:   true,
			RememberFilters: true,
		},
		Overlay: OverlaySettings{
			AutoHideMS:      400,
			Opacity:         1,
			Side:            SideCursor,
			GroupBySeller:   true,
			ListingColumns:  []ListingColumn{ColumnSeller, ColumnListed},
			Scale:           1.0,
			Width:           PanelWidthDefault,
			BackdropDim:     0.6,
			ReadyNotice:     true,
			Links:           LinkSettings{Poe2db: true, Wiki: true, CraftOfExile: true},
			Results:         ResultsAbove,
			ResultsOverflow: OverflowNone,
		},
		Waystone: WaystoneSettings{Flags: flags},
		Chat: ChatSettings{
			Commands: []ChatCommand{
				cmd(platform.NewChord("F5"), "/hideout"),
				cmd(platform.UnboundChord(), "/kingsmarch"),
				cmd(platform.UnboundChord(), "/exit"),
				cmd(platform.UnboundChord(), "@last ty"),
				cmd(platform.UnboundChord(), "/kick @last"),
				cmd(platform.UnboundChord(), "/invite @last"),
				cmd(platform.UnboundChord(), "/tradewith @last"),
				cmd(platform.UnboundChord(), "/hideout @last"),
			},
		},
		Stash: StashSettings{Searches: []StashSearch{}},
		Summary: SummarySettings{
			Sections:        []SummarySection{SectionCompareBuild, SectionPriceCheck},
			CompareListings: true,
		},
		Pob: PobSettings{
			Port: pob.DefaultPort,
			// Path of Building counts flasks and charms only while they are switched on in the
			// build, so comparing them usually shows nothing.
			Classes: slices.DeleteFunc(slices.Clone(pob.Comparable), func(k core.ItemClassKind) bool {
				return k == core.ClassLifeFlask || k == core.ClassManaFlask || k == core.ClassCharm
			}),
			BothSlots: true,
		},
		UI: UISettings{
			Language:       "en",
			Theme:          ThemeSystem,
			Palette:        PaletteEmber,
			StartMinimised: true,
			CheckUpdates:   true,
		},
	}
}

// Clone returns a deep copy, so the copy can be changed (or handed to another goroutine)
// without touching s.
func (s Settings) Clone() Settings {
	c := s
	if p := s.League.League; p != nil {
		c.League.League = new(*p)
	}
	if p := s.Trade.Contact; p != nil {
		c.Trade.Contact = new(*p)
	}
	if p := s.Trade.POESESSID; p != nil {
		c.Trade.POESESSID = new(*p)
	}
	if p := s.Platform.BackendOverride; p != nil {
		c.Platform.BackendOverride = new(*p)
	}
	c.Hotkeys.ItemSummary = cloneChord(s.Hotkeys.ItemSummary)
	c.Hotkeys.ItemSummaryPinned = cloneOptionalChord(s.Hotkeys.ItemSummaryPinned)
	c.Hotkeys.PriceCheck = cloneChord(s.Hotkeys.PriceCheck)
	c.Hotkeys.PriceCheckPinned = cloneOptionalChord(s.Hotkeys.PriceCheckPinned)
	c.Hotkeys.OpenSettings = cloneChord(s.Hotkeys.OpenSettings)
	c.Hotkeys.CompareBuild = cloneChord(s.Hotkeys.CompareBuild)
	c.Hotkeys.CompareBuildPinned = cloneOptionalChord(s.Hotkeys.CompareBuildPinned)
	c.Hotkeys.OpenTrade = cloneChord(s.Hotkeys.OpenTrade)
	c.Overlay.ListingColumns = slices.Clone(s.Overlay.ListingColumns)
	c.Waystone.Flags = maps.Clone(s.Waystone.Flags)
	c.Summary.Sections = slices.Clone(s.Summary.Sections)
	c.Pob.Classes = slices.Clone(s.Pob.Classes)
	c.Chat.Commands = slices.Clone(s.Chat.Commands)
	for i := range c.Chat.Commands {
		c.Chat.Commands[i].Chord = cloneChord(c.Chat.Commands[i].Chord)
	}
	c.Stash.Searches = slices.Clone(s.Stash.Searches)
	for i := range c.Stash.Searches {
		c.Stash.Searches[i].Chord = cloneChord(c.Stash.Searches[i].Chord)
	}
	return c
}

func cloneChord(c platform.Chord) platform.Chord {
	return platform.Chord{Modifiers: slices.Clone(c.Modifiers), Key: c.Key}
}

func cloneOptionalChord(c *platform.Chord) *platform.Chord {
	if c == nil {
		return nil
	}
	return new(cloneChord(*c))
}

// MarshalJSON writes the settings for the frontend: unset options as null, nil lists and
// maps as [] and {}, map keys sorted.
func (s Settings) MarshalJSON() ([]byte, error) {
	type plain Settings
	return json.Marshal(plain(s), json.Deterministic(true))
}

// UnmarshalJSON reads settings sent by the frontend with the same rules as a settings
// file: missing fields take their defaults, unknown fields are ignored, and wrong types,
// unknown enum values, missing required fields (chat command / stash search / chord
// fields) and null outside the optional fields are errors. Migrations and validation do
// not run; callers validate.
func (s *Settings) UnmarshalJSON(b []byte) error {
	doc, err := decodeJSONDocument(b)
	if err != nil {
		return err
	}
	out, err := decodeDocument(doc)
	if err != nil {
		return err
	}
	*s = out
	return nil
}

// UnmarshalText accepts only the [ResultsLayout] values.
func (v *ResultsLayout) UnmarshalText(b []byte) error {
	return setEnum(v, b, ResultsAbove, ResultsBelow, ResultsLeft, ResultsRight)
}

// UnmarshalText accepts only the [ResultsOverflow] values.
func (v *ResultsOverflow) UnmarshalText(b []byte) error {
	return setEnum(v, b, OverflowNone, OverflowLeft, OverflowRight)
}

// UnmarshalText accepts only the [PinnedModifier] values.
func (v *PinnedModifier) UnmarshalText(b []byte) error {
	return setEnum(v, b, PinnedOff, PinnedAlt, PinnedShift)
}

// UnmarshalText accepts only the [SummarySection] values.
func (v *SummarySection) UnmarshalText(b []byte) error {
	return setEnum(v, b, SectionPriceCheck, SectionCompareBuild)
}

// UnmarshalText accepts only the [ListingColumn] values.
func (v *ListingColumn) UnmarshalText(b []byte) error {
	return setEnum(v, b, ColumnSeller, ColumnItemLevel, ColumnStock, ColumnListed)
}

// UnmarshalText accepts only the [OverlaySide] values.
func (v *OverlaySide) UnmarshalText(b []byte) error {
	return setEnum(v, b, SideCursor, SideLeft, SideRight, SideLast)
}

// UnmarshalText accepts only the [ModFlag] values.
func (v *ModFlag) UnmarshalText(b []byte) error {
	return setEnum(v, b, FlagDanger, FlagWarn, FlagGood)
}

// UnmarshalText accepts only the [Theme] values.
func (v *Theme) UnmarshalText(b []byte) error {
	return setEnum(v, b, ThemeSystem, ThemeDark, ThemeLight)
}

// UnmarshalText accepts only the [Palette] values.
func (v *Palette) UnmarshalText(b []byte) error {
	return setEnum(v, b, PaletteEmber, PaletteGraphite, PaletteAbyss)
}

func setEnum[T ~string](dst *T, text []byte, values ...T) error {
	if err := oneOf(values...)(string(text)); err != nil {
		return err
	}
	*dst = T(text)
	return nil
}

func oneOf[T ~string](values ...T) func(string) error {
	return func(s string) error {
		if slices.Contains(values, T(s)) {
			return nil
		}
		quoted := make([]string, len(values))
		for i, v := range values {
			quoted[i] = "`" + string(v) + "`"
		}
		return fmt.Errorf("unknown variant `%s`, expected one of %s", s, strings.Join(quoted, ", "))
	}
}
