package core

import (
	"regexp"
	"slices"
	"strings"
)

// statFits reports whether a stat can be the one behind mod on item.
type statFits func(item *ParsedItem, mod *Modifier) bool

// ambiguousStats tells apart trade stats that share their text, by the stat hash after the
// group prefix. The trade API lists them without saying which items carry which. Taken from
// live trade2 listings in Conquerors of Wraeclast on 2026-12-23; a stat with [never] had no
// listings at all.
var ambiguousStats = map[string]statFits{
	// #% increased Critical Hit Chance
	"stat_2375316951": onWeapon,
	"stat_587431675":  not(onWeapon),
	// # to Spirit
	"stat_2704225257": func(item *ParsedItem, mod *Modifier) bool { return mod.Kind == ModRune && !onWeapon(item, mod) },
	"stat_3981240776": func(item *ParsedItem, mod *Modifier) bool { return mod.Kind != ModRune || onWeapon(item, mod) },
	// # to maximum Runic Ward
	"stat_774059442":  wardOnArmour,
	"stat_3336230913": not(wardOnArmour),
	// #% more Spell Damage
	"stat_2886964002": rolledOnStaff,
	"stat_3217704906": onClass(ClassFocus),
	"stat_586295982": func(item *ParsedItem, mod *Modifier) bool {
		return item.Class.Kind != ClassFocus && !rolledOnStaff(item, mod)
	},
	// #% more Spell Fire Damage
	"stat_2819922232": onStaff,
	"stat_1727490735": not(onStaff),
	// # to all Attributes: weapons and runes can have the other stat too.
	"stat_2897413282": func(item *ParsedItem, mod *Modifier) bool { return isRune(item, mod) || onWeapon(item, mod) },
	// Dazes on Hit
	"stat_2933846633": isUnique,
	"stat_3146310524": not(isUnique),
	// Has # Charm Slot
	"stat_2582079000": onClass(ClassBelt),
	"stat_1416292992": not(onClass(ClassBelt)),
	// #% increased Rarity of Items found / Your other Modifiers to Rarity ... do not apply
	"stat_2261942307": onClass(ClassBodyArmour),
	"stat_1602191394": not(onClass(ClassBodyArmour)),
	// #% increased Experience gain
	"stat_57434274":   onClass(ClassTablet),
	"stat_3666934677": not(onClass(ClassTablet)),
	// Map contains an additional Essence / Shrine: Overseer Tablets have a suffix with the
	// first stat besides the prefix every tablet can have.
	"stat_2162684861": overseerSuffix,
	"stat_395808938":  not(onSuffix),
	"stat_3042527515": overseerSuffix,
	"stat_1468737867": not(onSuffix),
	// Enemies in your Presence are Blinded: the other stat is only on Sandstorm Visage.
	"stat_1464727508": named("Sandstorm Visage"),
	"stat_2080373320": not(named("Sandstorm Visage")),
	// Upgrading Forgemark: weapons can have this one or the one labelled for weapons.
	"forgemarked|16": onWeapon,
	// #% increased Gold found in this Area
	"stat_1133965702": never,
	// Delirium Fog in Area lasts # additional seconds before dissipating
	"stat_1174954559": never,
	// Every 10 seconds, gain a random non-damaging Shrine buff for 20 seconds
	"stat_2625554454": never,
	// Iron Reflexes
	"stat_326965591": never,
	// # to Level of all Herald of Blood / Tamed Companion / Skeletal Sniper Skills
	"stat_448592698|186": never,
	"stat_448592698|193": never,
	"stat_448592698|160": never,
}

// jewelKeystonePrefix starts the stats of the random keystone on a unique jewel; elsewhere a
// keystone has a stat of its own.
const jewelKeystonePrefix = "stat_3831171903|"

// labels are the endings the trade API gives some stat texts to say where they go.
var labels = map[string]statFits{
	"(Flask)":     onClass(ClassLifeFlask, ClassManaFlask),
	"(Charm)":     onClass(ClassCharm),
	"(Weapons)":   onWeapon,
	"(Armour)":    func(item *ParsedItem, mod *Modifier) bool { return onArmour(item, mod) || item.Class.Kind == ClassBelt },
	"(Jewellery)": onClass(ClassAmulet, ClassRing),
	"(Jewel)":     onClass(ClassJewel),
}

// cutLabel splits one of the [labels] off a stat text.
func cutLabel(text string) (rest, label string) {
	if i := strings.LastIndexByte(text, ' '); i >= 0 && labels[text[i+1:]] != nil {
		return text[:i], text[i+1:]
	}
	return text, ""
}

func fits(stat *StatDef, item *ParsedItem, mod *Modifier) bool {
	if _, label := cutLabel(stat.Text); label != "" {
		return labels[label](item, mod)
	}
	_, hash, _ := strings.Cut(stat.ID, ".")
	if strings.HasPrefix(hash, jewelKeystonePrefix) {
		return onUniqueJewel(item)
	}
	if fit, ok := ambiguousStats[hash]; ok {
		return fit(item, mod)
	}
	return true
}

// statNumberRe matches the placeholders and the literal numbers of a stat text.
var statNumberRe = regexp.MustCompile(`#|` + numberRe.String())

// fixedNumbers reports which numbers on the item are part of the stat's text, or nil if none
// are or the texts do not line up (an alias can have other numbers).
func fixedNumbers(stat *StatDef, mod *Modifier) []bool {
	want, got := statNumberRe.FindAllString(stat.Text, -1), numberRe.FindAllString(mod.Text, -1)
	if len(want) != len(got) || len(got) != len(mod.Values) || !sameNumbers(stat, mod) {
		return nil
	}
	fixed := make([]bool, len(want))
	for i := range want {
		fixed[i] = want[i] != "#"
	}
	if !slices.Contains(fixed, true) {
		return nil
	}
	return fixed
}

// sameNumbers reports whether the fixed numbers in the stat's text are the ones on the item,
// e.g. for `#% increased Attack Speed per 10 Dexterity` and `... per 25 Dexterity`.
func sameNumbers(stat *StatDef, mod *Modifier) bool {
	want, got := statNumberRe.FindAllString(stat.Text, -1), numberRe.FindAllString(mod.Text, -1)
	if len(want) != len(got) {
		return true
	}
	for i := range want {
		if want[i] != "#" && want[i] != got[i] {
			return false
		}
	}
	return true
}

func never(*ParsedItem, *Modifier) bool { return false }

func not(fit statFits) statFits {
	return func(item *ParsedItem, mod *Modifier) bool { return !fit(item, mod) }
}

func onClass(kinds ...ItemClassKind) statFits {
	return func(item *ParsedItem, _ *Modifier) bool {
		return slices.Contains(kinds, item.Class.Kind)
	}
}

func named(name string) statFits {
	return func(item *ParsedItem, _ *Modifier) bool { return item.Name != nil && *item.Name == name }
}

func onWeapon(item *ParsedItem, _ *Modifier) bool { return item.Class.Kind == ClassWeapon }

func onStaff(item *ParsedItem, _ *Modifier) bool { return item.Class == WeaponClass("Staves") }

// rolledOnStaff: unique staves have the wand stat.
func rolledOnStaff(item *ParsedItem, mod *Modifier) bool {
	return onStaff(item, mod) && !isUnique(item, mod)
}

func onArmour(item *ParsedItem, _ *Modifier) bool {
	return item.Class.Kind != ClassWeapon && prefersLocal(item.Class)
}

func wardOnArmour(item *ParsedItem, mod *Modifier) bool {
	return mod.Kind != ModImplicit && onArmour(item, mod)
}

func onUniqueJewel(item *ParsedItem) bool {
	return item.Class.Kind == ClassJewel && item.Rarity == RarityUnique
}

func isUnique(item *ParsedItem, _ *Modifier) bool { return item.Rarity == RarityUnique }

func isRune(_ *ParsedItem, mod *Modifier) bool { return mod.Kind == ModRune }

func onSuffix(_ *ParsedItem, mod *Modifier) bool {
	return mod.Advanced != nil && mod.Advanced.Affix != nil && *mod.Advanced.Affix == AffixSuffix
}

// overseerSuffix also holds when a plain copy leaves the affix unknown.
func overseerSuffix(item *ParsedItem, mod *Modifier) bool {
	affixUnknown := mod.Advanced == nil || mod.Advanced.Affix == nil
	return strings.Contains(item.BaseType, "Overseer Tablet") && (affixUnknown || onSuffix(item, mod))
}
