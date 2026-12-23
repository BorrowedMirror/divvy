package config

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/knadh/koanf/v2"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// migrationStep upgrades a raw document in place from version i to i + 1, where i is the
// step's index in [migrations].
type migrationStep func(doc *koanf.Koanf) error

// migrations are the ordered steps; migrations[i] upgrades vi -> v(i+1). To add a version,
// append a step and bump [SettingsVersion] (a test checks there is one step per version).
var migrations = []migrationStep{migrateV0ToV1, migrateV1ToV2, migrateV2ToV3}

// NewDocument parses settings TOML into a raw koanf document (keys as written, no
// defaults), the form [Migrate] works on.
func NewDocument(text []byte) (*koanf.Koanf, error) {
	m, err := tomlParser.Unmarshal(text)
	if err != nil {
		return nil, &ParseError{Err: err}
	}
	k := newKoanf()
	if err := k.Load(mapProvider(m), nil); err != nil {
		return nil, &ParseError{Err: err}
	}
	return k, nil
}

// Migrate upgrades a raw settings document (as parsed from TOML, before defaults) from any
// older version to [SettingsVersion], in place.
func Migrate(doc *koanf.Koanf) error {
	found, err := documentVersion(doc)
	if err != nil {
		return err
	}
	if found > SettingsVersion {
		return &TooNewError{Found: found}
	}
	for _, step := range migrations[found:] {
		if err := step(doc); err != nil {
			return err
		}
	}
	return nil
}

func documentVersion(doc *koanf.Koanf) (uint32, error) {
	if !doc.Exists("version") {
		return 0, nil
	}
	switch v := doc.Get("version").(type) {
	case int64:
		if v < 0 || v > math.MaxUint32 {
			return 0, invalidf("version", "%d is not a valid version", v)
		}
		return uint32(v), nil
	default:
		return 0, invalidf("version", "expected an integer, found %s", typeStr(v))
	}
}

func typeStr(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case int64:
		return "integer"
	case float64:
		return "float"
	case bool:
		return "boolean"
	case []any:
		return "array"
	case map[string]any:
		return "table"
	}
	return "datetime"
}

// section checks that the top-level key name is a table, or absent (setting a key below it
// creates it).
func section(doc *koanf.Koanf, name string) error {
	if !doc.Exists(name) {
		return nil
	}
	if _, ok := doc.Get(name).(map[string]any); !ok {
		return invalid(name, "expected a table")
	}
	return nil
}

func set(doc *koanf.Koanf, path string, v any) error {
	// Replace any old value whole: koanf's Set would merge a table into an existing one.
	doc.Delete(path)
	return doc.Set(path, v)
}

func migrateV0ToV1(doc *koanf.Koanf) error {
	// v0 (unversioned, pre-sections) stored `league`, `hotkey` and `online_only` at the top
	// level:
	//
	//	league = "Standard"
	//	hotkey = "Ctrl+D"
	//	online_only = false
	//
	// v1 moves them into `[league]`, `[hotkeys]` and `[trade]` (`online_only` becomes
	// `sellers`). An explicit v0 league meant "always use this league", i.e. auto-detect off;
	// an empty one meant auto-detect.
	if doc.Exists("league") {
		switch v := doc.Get("league").(type) {
		case string:
			doc.Delete("league")
			if strings.TrimSpace(v) == "" {
				if err := doc.Set(key("league", "auto_detect"), true); err != nil {
					return err
				}
			} else {
				if err := doc.Set(key("league", "auto_detect"), false); err != nil {
					return err
				}
				if err := doc.Set(key("league", "league"), v); err != nil {
					return err
				}
			}
		case map[string]any:
			// Already sectioned, merely missing a version number.
		default:
			return invalidf("league", "expected a string, found %s", typeStr(v))
		}
	}
	if doc.Exists("hotkey") {
		v := doc.Get("hotkey")
		doc.Delete("hotkey")
		raw, ok := v.(string)
		if !ok {
			return invalid("hotkey", "expected a string")
		}
		chord, err := platform.ParseChord(raw)
		if err != nil {
			return invalid("hotkey", err.Error())
		}
		if err := section(doc, "hotkeys"); err != nil {
			return err
		}
		if err := set(doc, key("hotkeys", "price_check"), chordMap(chord)); err != nil {
			return err
		}
	}
	if doc.Exists("online_only") {
		v := doc.Get("online_only")
		doc.Delete("online_only")
		online, ok := v.(bool)
		if !ok {
			return invalid("online_only", "expected a boolean")
		}
		if err := section(doc, "trade"); err != nil {
			return err
		}
		sellers := "any"
		if online {
			sellers = "online"
		}
		if err := set(doc, key("trade", "sellers"), sellers); err != nil {
			return err
		}
	}
	if err := set(doc, "version", int64(1)); err != nil {
		return fmt.Errorf("set version: %w", err)
	}
	return nil
}

func migrateV1ToV2(doc *koanf.Koanf) error {
	if doc.Get(key("overlay", "results")) == "auto" {
		if err := set(doc, key("overlay", "results"), "below"); err != nil {
			return err
		}
		if err := set(doc, key("overlay", "results_overflow"), "right"); err != nil {
			return err
		}
	}
	if err := set(doc, "version", int64(2)); err != nil {
		return fmt.Errorf("set version: %w", err)
	}
	return nil
}

func migrateV2ToV3(doc *koanf.Koanf) error {
	// v3 adds the item summary, which takes the price check's default keys: Ctrl+D, and Ctrl+Alt+D
	// pinned. The price check gets its new default instead, and pinned that with Alt. Keys the user
	// chose for it stay. A hotkey whose new key something else has gets none, and so does the summary
	// where the user cleared the price check's.
	if err := section(doc, "hotkeys"); err != nil {
		return err
	}
	unbind := func(field string) error {
		return set(doc, key("hotkeys", field), chordMap(platform.UnboundChord()))
	}
	// free drops a price check key the summary takes, and reports whether it did.
	free := func(field string, taken platform.Chord) bool {
		path := key("hotkeys", field)
		had := doc.Get(path)
		if had != nil && !isChord(had, taken) {
			return false
		}
		doc.Delete(path)
		return true
	}
	cleared := func(field string) bool {
		had := doc.Get(key("hotkeys", field))
		return had != nil && rawChord(had).IsUnbound()
	}
	summary, price := platform.NewChord("KeyD", platform.Ctrl), platform.NewChord("KeyP", platform.Ctrl)
	summaryPinned := platform.NewChord("KeyD", platform.Ctrl, platform.Alt)

	priceCleared, pinnedCleared := cleared("price_check"), cleared("price_check_pinned")
	if free("price_check", summary) {
		if hasChord(doc.Raw(), price) {
			price = platform.UnboundChord()
			if err := unbind("price_check"); err != nil {
				return err
			}
		}
	} else {
		price = rawChord(doc.Get(key("hotkeys", "price_check")))
	}
	summaryTaken := priceCleared || hasChord(doc.Raw(), summary)
	if summaryTaken {
		if err := unbind("item_summary"); err != nil {
			return err
		}
	}

	pinnedFreed := free("price_check_pinned", summaryPinned)
	switch {
	case pinnedCleared || hasChord(doc.Raw(), summaryPinned):
		if err := unbind("item_summary_pinned"); err != nil {
			return err
		}
	case summaryTaken:
		// Without a key of its own there is nothing to add Alt to.
		if err := set(doc, key("hotkeys", "item_summary_pinned"), chordMap(summaryPinned)); err != nil {
			return err
		}
	}
	hotkeys := HotkeySettings{PinnedModifier: PinnedAlt}
	if pinnedFreed && hasChord(doc.Raw(), hotkeys.PinnedChord(nil, price)) {
		if err := unbind("price_check_pinned"); err != nil {
			return err
		}
	}
	if err := set(doc, "version", int64(3)); err != nil {
		return fmt.Errorf("set version: %w", err)
	}
	return nil
}

// hasChord reports whether chord is anywhere in v, a raw document or part of one.
func hasChord(v any, chord platform.Chord) bool {
	switch v := v.(type) {
	case map[string]any:
		if isChord(v, chord) {
			return true
		}
		for _, child := range v {
			if hasChord(child, chord) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, func(child any) bool { return hasChord(child, chord) })
	}
	return false
}

func isChord(v any, chord platform.Chord) bool {
	c := rawChord(v)
	return !c.IsUnbound() && chordKey(c) == chordKey(chord)
}

// rawChord reads a chord of a raw document; anything else is an unbound one.
func rawChord(v any) platform.Chord {
	m, _ := v.(map[string]any)
	c := platform.UnboundChord()
	c.Key, _ = m["key"].(string)
	mods, _ := m["modifiers"].([]any)
	for _, mod := range mods {
		s, _ := mod.(string)
		c.Modifiers = append(c.Modifiers, platform.KeyModifier(s))
	}
	return c
}
