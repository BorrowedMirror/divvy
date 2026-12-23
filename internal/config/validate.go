package config

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/pob"
)

// modifierKeyCodes are `KeyboardEvent.code` names (and common aliases) that are modifiers,
// not chord keys.
var modifierKeyCodes = []string{
	"Control", "ControlLeft", "ControlRight", "Ctrl",
	"Alt", "AltLeft", "AltRight", "AltGraph", "Option",
	"Shift", "ShiftLeft", "ShiftRight",
	"Meta", "MetaLeft", "MetaRight", "OSLeft", "OSRight", "Cmd", "Super", "Win",
}

func validateChord(field string, chord platform.Chord) error {
	key := strings.TrimSpace(chord.Key)
	if key == "" {
		// An explicitly cleared hotkey ("Not set"); modifiers alone are not a chord.
		if len(chord.Modifiers) == 0 {
			return nil
		}
		return invalid(field, "chord has no key")
	}
	for _, m := range modifierKeyCodes {
		if strings.EqualFold(m, key) {
			return invalidf(field, "`%s` is a modifier; a chord needs a non-modifier key", key)
		}
	}
	return nil
}

var modifierOrder = []platform.KeyModifier{platform.Ctrl, platform.Alt, platform.Shift, platform.Meta}

func rank(m platform.KeyModifier) int {
	if i := slices.Index(modifierOrder, m); i >= 0 {
		return i
	}
	return len(modifierOrder)
}

func chordKey(chord platform.Chord) string {
	// The canonical form for comparing chords: modifier order and duplicates don't matter.
	mods := slices.Clone(chord.Modifiers)
	slices.SortStableFunc(mods, func(a, b platform.KeyModifier) int {
		return cmp.Compare(rank(a), rank(b))
	})
	mods = slices.Compact(mods)
	var b strings.Builder
	for _, m := range mods {
		b.WriteString(string(m))
		b.WriteByte('+')
	}
	b.WriteByte(0)
	b.WriteString(strings.TrimSpace(chord.Key))
	return b.String()
}

func isASCIIGraphic(c rune) bool { return c >= 0x21 && c <= 0x7e }

func isASCIIAlphanumeric(c rune) bool {
	return ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

func looksLikeEmail(s string) bool {
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || strings.Contains(domain, "@") {
		return false
	}
	for _, c := range s {
		if !isASCIIGraphic(c) || strings.ContainsRune(";(),<>", c) {
			return false
		}
	}
	labels := strings.Split(domain, ".")
	return len(labels) >= 2 && !slices.Contains(labels, "")
}

// Validate checks semantic constraints (ranges, chords distinct, ...).
func Validate(s *Settings) error {
	if s.Version > SettingsVersion {
		return &TooNewError{Found: s.Version}
	}

	if !s.League.AutoDetect && (s.League.League == nil || strings.TrimSpace(*s.League.League) == "") {
		return invalid("league.league", "must be set when league.auto_detect is false")
	}

	if len(s.Chat.Commands) > MaxMacros || len(s.Stash.Searches) > MaxMacros {
		return invalidf("chat.commands", "at most %d chat commands and stash searches", MaxMacros)
	}
	type text struct{ field, text string }
	var texts []text
	for _, c := range s.Chat.Commands {
		texts = append(texts, text{"chat.commands", c.Text})
	}
	for _, c := range s.Stash.Searches {
		texts = append(texts, text{"stash.searches", c.Text})
	}
	for _, t := range texts {
		if len(t.text) > 200 || strings.Contains(t.text, "\n") {
			return invalid(t.field, "text must be one line of at most 200 characters")
		}
	}
	if len(s.Chat.GameLog) > 1024 || strings.Contains(s.Chat.GameLog, "\n") {
		return invalid("chat.game_log", "the game log path must be one line of at most 1024 characters")
	}
	type hotkey struct {
		field string
		chord platform.Chord
	}
	hotkeys := []hotkey{
		{"hotkeys.item_summary", s.Hotkeys.ItemSummary},
		{"hotkeys.item_summary_pinned", s.Hotkeys.PinnedChord(s.Hotkeys.ItemSummaryPinned, s.Hotkeys.ItemSummary)},
		{"hotkeys.price_check", s.Hotkeys.PriceCheck},
		{"hotkeys.price_check_pinned", s.Hotkeys.PinnedChord(s.Hotkeys.PriceCheckPinned, s.Hotkeys.PriceCheck)},
		{"hotkeys.open_settings", s.Hotkeys.OpenSettings},
		{"hotkeys.open_trade", s.Hotkeys.OpenTrade},
	}
	if s.Pob.Enabled {
		// Off, they are not registered, so their defaults must not clash with a hotkey the user chose.
		hotkeys = append(hotkeys,
			hotkey{"hotkeys.compare_build", s.Hotkeys.CompareBuild},
			hotkey{"hotkeys.compare_build_pinned", s.Hotkeys.PinnedChord(s.Hotkeys.CompareBuildPinned, s.Hotkeys.CompareBuild)})
	}
	for i, c := range s.Chat.Commands {
		hotkeys = append(hotkeys, hotkey{fmt.Sprintf("chat.commands[%d]", i), c.Chord})
	}
	for i, c := range s.Stash.Searches {
		hotkeys = append(hotkeys, hotkey{fmt.Sprintf("stash.searches[%d]", i), c.Chord})
	}
	for i, h := range hotkeys {
		if err := validateChord(h.field, h.chord); err != nil {
			return err
		}
		if h.chord.IsUnbound() {
			continue
		}
		k := chordKey(h.chord)
		for _, other := range hotkeys[:i] {
			if chordKey(other.chord) == k {
				return invalidf(h.field, "`%s` is already bound to %s", h.chord, other.field)
			}
		}
	}

	if len(s.Waystone.Flags) > 500 {
		return invalid("waystone.flags", "at most 500 flagged mods of 1-300 characters")
	}
	for k := range s.Waystone.Flags {
		if strings.TrimSpace(k) == "" || len(k) > 300 {
			return invalid("waystone.flags", "at most 500 flagged mods of 1-300 characters")
		}
	}
	if !(s.Overlay.Scale >= 0.75 && s.Overlay.Scale <= 1.5) {
		return invalidf("overlay.scale", "%s is not within 0.75..=1.5", formatFloat(s.Overlay.Scale))
	}
	if w := s.Overlay.Width; w < PanelWidthMin || w > PanelWidthMax {
		return invalidf("overlay.width", "%d is not within %d..=%d", w, PanelWidthMin, PanelWidthMax)
	}
	if h := s.Overlay.MaxHeight; h != 0 && (h < PanelMaxHeightMin || h > PanelMaxHeightMax) {
		return invalidf("overlay.max_height", "%d is not 0 or within %d..=%d", h, PanelMaxHeightMin, PanelMaxHeightMax)
	}
	if !(s.Overlay.BackdropDim >= 0 && s.Overlay.BackdropDim <= 0.9) {
		return invalidf("overlay.backdrop_dim", "%s is not within 0..=0.9", formatFloat(s.Overlay.BackdropDim))
	}
	if n := s.Trade.ListingCount; n < 10 || n > 100 || n%10 != 0 {
		return invalidf("trade.listing_count", "%d is not 10, 20, ... 100", n)
	}
	cols := s.Overlay.ListingColumns
	for i, col := range cols {
		if slices.Contains(cols[:i], col) {
			return invalid("overlay.listing_columns", "a column is listed twice")
		}
	}
	sections := s.Summary.Sections
	if len(sections) == 0 {
		return invalid("summary.sections", "must show at least one section")
	}
	for i, section := range sections {
		if slices.Contains(sections[:i], section) {
			return invalid("summary.sections", "a section is listed twice")
		}
	}
	if s.Pob.Port < 1024 {
		return invalidf("pob.port", "%d is not within 1024..=65535", s.Pob.Port)
	}
	for i, k := range s.Pob.Classes {
		if !slices.Contains(pob.Comparable, k) {
			return invalidf("pob.classes", "`%s` cannot be compared", k)
		}
		if slices.Contains(s.Pob.Classes[:i], k) {
			return invalid("pob.classes", "a class is listed twice")
		}
	}
	if !(s.Trade.WidenPct >= 0 && s.Trade.WidenPct <= 100) {
		return invalidf("trade.widen_pct", "%s is not within 0..=100", formatFloat(s.Trade.WidenPct))
	}
	if c := s.Trade.Contact; c != nil && !looksLikeEmail(*c) {
		return invalidf("trade.contact", "`%s` does not look like an e-mail address", *c)
	}

	if sid := s.Trade.POESESSID; sid != nil && *sid != "" {
		for _, c := range *sid {
			if !isASCIIAlphanumeric(c) {
				return invalid("trade.poesessid", "must contain only ASCII letters and digits")
			}
		}
	}

	if !(s.Overlay.Opacity >= 0.1 && s.Overlay.Opacity <= 1.0) {
		return invalidf("overlay.opacity", "%s is not within 0.1..=1.0", formatFloat(s.Overlay.Opacity))
	}
	if s.Overlay.AutoHideMS > 10_000 {
		return invalidf("overlay.auto_hide_ms", "%d exceeds 10000", s.Overlay.AutoHideMS)
	}
	return nil
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
