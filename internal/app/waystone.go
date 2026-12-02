package app

import (
	"cmp"
	"iter"
	"slices"
	"strings"
)

// WaystoneModGroup is what a waystone mod affects, for grouping the catalogue. Sent to the
// frontend. Groups order as declared (player, monster, area), not alphabetically.
type WaystoneModGroup string

// WaystoneModGroup values.
const (
	WaystonePlayer  WaystoneModGroup = "player"
	WaystoneMonster WaystoneModGroup = "monster"
	WaystoneArea    WaystoneModGroup = "area"
)

// In sort order.
var waystoneModGroups = []WaystoneModGroup{WaystonePlayer, WaystoneMonster, WaystoneArea}

// UnmarshalText accepts only the [WaystoneModGroup] values.
func (g *WaystoneModGroup) UnmarshalText(b []byte) error {
	return parseEnum(g, b, waystoneModGroups...)
}

func (g WaystoneModGroup) rank() int {
	if i := slices.Index(waystoneModGroups, g); i >= 0 {
		return i
	}
	return len(waystoneModGroups)
}

// WaystoneMod is one entry of the waystone mod catalogue (Text is the mod template, `#` for
// numbers). Sent to the frontend.
type WaystoneMod struct {
	Text  string           `json:"text"`
	Group WaystoneModGroup `json:"group"`
}

func compareWaystoneMods(a, b WaystoneMod) int {
	return cmp.Or(cmp.Compare(a.Group.rank(), b.Group.rank()), strings.Compare(a.Text, b.Text))
}

// Seen on real waystones, but missing from the trade site's stat list.
var extraWaystoneMods = []string{"Players have -#% to all maximum Resistances", "Monsters have #% increased Life"}

var monsterPrefixes = []string{"Monsters ", "Rare Monsters", "Magic Monsters", "Map Boss", "Delirium Monsters"}

func waystoneGroup(text string) (group WaystoneModGroup, ok bool) {
	switch {
	case strings.HasPrefix(text, "Players "):
		return WaystonePlayer, true
	case slices.ContainsFunc(monsterPrefixes, func(p string) bool { return strings.HasPrefix(text, p) }):
		return WaystoneMonster, true
	case strings.HasPrefix(text, "Area "), strings.HasPrefix(text, "Map "),
		strings.Contains(text, "in this Area"), strings.Contains(text, "Pack Size"):
		return WaystoneArea, true
	}
	return "", false
}

func waystoneCatalog(explicitStatTexts iter.Seq[string]) []WaystoneMod {
	var out []WaystoneMod
	add := func(t string) {
		if strings.Contains(t, "\n") {
			return
		}
		if g, ok := waystoneGroup(t); ok {
			out = append(out, WaystoneMod{Text: t, Group: g})
		}
	}
	for t := range explicitStatTexts {
		add(t)
	}
	for _, t := range extraWaystoneMods {
		add(t)
	}
	slices.SortStableFunc(out, compareWaystoneMods)
	return slices.CompactFunc(out, func(a, b WaystoneMod) bool { return a.Text == b.Text })
}
