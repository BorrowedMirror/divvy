package pob

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/core"
)

// Verdict sums up an item against the one it would replace.
type Verdict string

// Verdict values.
const (
	// VerdictUpgrade is more damage or effective hit pool, and less of neither.
	VerdictUpgrade Verdict = "upgrade"
	// VerdictDowngrade is less damage or effective hit pool, and more of neither.
	VerdictDowngrade Verdict = "downgrade"
	// VerdictTradeOff is more of one and less of the other.
	VerdictTradeOff Verdict = "trade_off"
	// VerdictSimilar is no notable change to either.
	VerdictSimilar Verdict = "similar"
	// VerdictEquipped is the item that is already in the slot.
	VerdictEquipped Verdict = "equipped"
	// VerdictUnclear is a build whose damage is mostly over time or from minions, which the preview
	// leaves out.
	VerdictUnclear Verdict = "unclear"
)

// Stats, as Path of Building names them, that decide the verdict.
const (
	statHitDPS      = "TotalDPS"
	statCombinedDPS = "CombinedDPS"
	statDotDPS      = "TotalDotDPS"
	statEHP         = "TotalEHP"
	statMinionDPS   = "Minion.CombinedDPS"
)

// otherStats are shown after the damage, in this order.
var otherStats = []string{
	statEHP, "Life", "EnergyShield", "Mana", "Spirit",
	"FireResist", "ColdResist", "LightningResist", "ChaosResist", "Armour", "Evasion",
	"Str", "Dex", "Int", "EffectiveMovementSpeedMod",
}

// A smaller relative change to damage or effective hit pool does not count towards the verdict.
const notableChange = 0.01

const maxSlots = 2

// StatChange is one stat before and after the swap.
type StatChange struct {
	// Stat is Path of Building's name for it, e.g. `TotalEHP`.
	Stat string  `json:"stat"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

// AttributeShort is an equipped item that would lose an attribute it needs.
type AttributeShort struct {
	Slot      string  `json:"slot"`
	Item      *string `json:"item"`
	Attribute string  `json:"attribute"`
	Required  float64 `json:"required"`
	Have      float64 `json:"have"`
}

// SlotComparison is the item scored in one slot.
type SlotComparison struct {
	Slot string `json:"slot"`
	// Replaces is the item in the slot now; null when it is empty.
	Replaces *string      `json:"replaces"`
	Verdict  Verdict      `json:"verdict"`
	Changes  []StatChange `json:"changes"`
	// RequirementsShort are the item's own requirements the character misses, e.g. `Str 121`.
	RequirementsShort []string         `json:"requirements_short"`
	OthersShort       []AttributeShort `json:"others_short"`
	// NotCounted are the item's lines Path of Building cannot calculate.
	NotCounted []string `json:"not_counted"`
}

// Build is the build open in PoB Redux.
type Build struct {
	Name  string `json:"name"`
	Level uint32 `json:"level"`
}

// Comparison is an item against the open build, best slot first.
type Comparison struct {
	Build Build `json:"build"`
	// Minions: minions deal most of the build's damage.
	Minions bool             `json:"minions"`
	Slots   []SlotComparison `json:"slots"`
}

// Comparable are the item classes that can be compared.
var Comparable = []core.ItemClassKind{
	core.ClassWeapon, core.ClassShield, core.ClassBuckler, core.ClassFocus, core.ClassQuiver,
	core.ClassHelmet, core.ClassBodyArmour, core.ClassGloves, core.ClassBoots,
	core.ClassAmulet, core.ClassRing, core.ClassBelt, core.ClassJewel,
	core.ClassLifeFlask, core.ClassManaFlask, core.ClassCharm,
}

type equipSlot struct {
	Slot   string `json:"slot"`
	ItemID int    `json:"itemId"`
}

type preview struct {
	Slot     string  `json:"slot"`
	Item     string  `json:"item"`
	Replaces *string `json:"replaces"`
	Delta    map[string]struct {
		From float64 `json:"from"`
		To   float64 `json:"to"`
	} `json:"delta"`
	RequirementsShort []string         `json:"requirementsShort"`
	OthersShort       []AttributeShort `json:"othersShort"`
	NotCounted        []string         `json:"notCounted"`
}

// Compare scores the item in every slot it could go in, without changing the build. text is the
// English item text.
func (c *Client) Compare(ctx context.Context, class core.ItemClass, text string) (Comparison, error) {
	if !slices.Contains(Comparable, class.Kind) {
		return Comparison{}, &ToolError{Message: "this item cannot be equipped"}
	}
	ch, err := c.character(ctx)
	if err != nil {
		return Comparison{}, err
	}
	var gear struct {
		Slots []equipSlot `json:"slots"`
	}
	if err := c.call(ctx, "get_items", map[string]any{}, &gear); err != nil {
		return Comparison{}, err
	}
	var now struct {
		Stats map[string]float64 `json:"stats"`
	}
	if err := c.call(ctx, "get_stats", map[string]any{"fields": []string{statHitDPS, statCombinedDPS, statDotDPS, statMinionDPS}}, &now); err != nil {
		return Comparison{}, err
	}
	damage := damageOf(now.Stats)
	if damage.hiddenDot {
		reported, err := c.reportsDot(ctx)
		if err != nil {
			return Comparison{}, err
		}
		damage.hiddenDot = !reported
	}

	var results []preview
	var refused error
	for _, slot := range candidateSlots(class, gear.Slots) {
		var p preview
		err := c.call(ctx, "preview_item", map[string]any{"item_text": text, "slot": slot}, &p)
		if _, ok := errors.AsType[*ToolError](err); ok {
			// One slot can refuse what another takes, e.g. an off-hand slot beside a bow.
			refused = cmp.Or(refused, err)
			continue
		}
		if err != nil {
			return Comparison{}, err
		}
		results = append(results, p)
	}
	if len(results) == 0 {
		return Comparison{}, cmp.Or(refused, error(&ToolError{Message: "the build has no slot for this item"}))
	}
	slices.SortStableFunc(results, func(a, b preview) int { return cmp.Compare(b.score(damage), a.score(damage)) })
	out := Comparison{Build: Build{Name: ch.Name, Level: ch.Level}, Minions: damage.minions, Slots: []SlotComparison{}}
	for _, p := range results[:min(len(results), maxSlots)] {
		out.Slots = append(out.Slots, p.comparison(damage))
	}
	return out, nil
}

// Equip puts the item in the slot of the open build. PoB Redux does not save the build by itself.
func (c *Client) Equip(ctx context.Context, text, slot string) error {
	return c.call(ctx, "equip_item_raw", map[string]any{"item_text": text, "slot": slot}, nil)
}

func candidateSlots(class core.ItemClass, gear []equipSlot) []string {
	switch class.Kind {
	case core.ClassHelmet:
		return []string{"Helmet"}
	case core.ClassBodyArmour:
		return []string{"Body Armour"}
	case core.ClassGloves:
		return []string{"Gloves"}
	case core.ClassBoots:
		return []string{"Boots"}
	case core.ClassAmulet:
		return []string{"Amulet"}
	case core.ClassBelt:
		return []string{"Belt"}
	case core.ClassShield, core.ClassBuckler, core.ClassFocus, core.ClassQuiver:
		return []string{"Weapon 2"}
	case core.ClassLifeFlask:
		return []string{"Flask 1"}
	case core.ClassManaFlask:
		return []string{"Flask 2"}
	case core.ClassWeapon:
		if canDualWield(class.Value) {
			return []string{"Weapon 1", "Weapon 2"}
		}
		return []string{"Weapon 1"}
	case core.ClassRing:
		return slotsNamed("Ring ", gear)
	case core.ClassJewel:
		return slotsNamed("Jewel ", gear)
	case core.ClassCharm:
		return slotsNamed("Charm ", gear)
	default:
		return nil
	}
}

func canDualWield(header string) bool {
	h := strings.ToLower(header)
	return strings.HasPrefix(h, "one hand ") || h == "daggers" || h == "claws"
}

func slotsNamed(prefix string, gear []equipSlot) []string {
	var taken []string
	for _, s := range gear {
		if !strings.HasPrefix(s.Slot, prefix) {
			continue
		}
		if s.ItemID == 0 {
			// Nobody replaces an item while the same kind of slot is empty.
			return []string{s.Slot}
		}
		taken = append(taken, s.Slot)
	}
	return taken
}

func (c *Client) reportsDot(ctx context.Context) (bool, error) {
	// PoB Redux up to 0.9.52 never previews damage over time. Later ones leave it out when it does
	// not change, so only the tool's description tells the two apart.
	r, err := c.request(ctx, "tools/list", "", nil)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(r.Result.Tools, func(t toolInfo) bool {
		return t.Name == "preview_item" && strings.Contains(t.Description, statDotDPS)
	}), nil
}

func (p *preview) relative(stat string) float64 {
	d := p.Delta[stat]
	return relative(d.From, d.To)
}

func relative(from, to float64) float64 {
	if from == to {
		return 0
	}
	if from == 0 {
		return math.Copysign(1, to)
	}
	return (to - from) / math.Abs(from)
}

// damageStats are the stats that make up a build's damage.
type damageStats struct {
	hit, dot float64
	// combined: CombinedDPS holds all of it. Path of Building leaves damage over time out of
	// CombinedDPS for skills it shows as average damage per use.
	combined bool
	// hiddenDot: more damage over time than hit damage, and nothing in the preview shows it.
	hiddenDot bool
	// minions deal more damage than the character, and the preview never has their stats.
	minions bool
}

func damageOf(stats map[string]float64) damageStats {
	hit, dot := stats[statHitDPS], stats[statDotDPS]
	combined := stats[statCombinedDPS] >= (hit+dot)*(1-notableChange)
	minions := stats[statMinionDPS] > max(stats[statCombinedDPS], hit+dot)
	return damageStats{hit: hit, dot: dot, combined: combined, hiddenDot: !combined && dot > hit, minions: minions}
}

func (p *preview) damage(d damageStats) []string {
	if _, ok := p.Delta[statHitDPS]; d.combined || !ok {
		// An item that disables the main skill leaves only CombinedDPS, at 0.
		return []string{statCombinedDPS, statDotDPS}
	}
	return []string{statHitDPS, statDotDPS}
}

func (p *preview) damageChange(d damageStats) float64 {
	if d.combined {
		return p.relative(statCombinedDPS)
	}
	hit, dot := d.hit, d.dot
	if c, ok := p.Delta[statHitDPS]; ok {
		hit = c.To
	} else if c, ok := p.Delta[statCombinedDPS]; ok && c.To == 0 {
		// The item disables the main skill.
		hit = 0
	}
	if c, ok := p.Delta[statDotDPS]; ok {
		dot = c.To
	}
	return relative(d.hit+d.dot, hit+dot)
}

func (p *preview) score(d damageStats) float64 { return p.relative(statEHP) + p.damageChange(d) }

func (p *preview) verdict(d damageStats) Verdict {
	if len(p.Delta) == 0 && p.Replaces != nil && *p.Replaces == p.Item {
		return VerdictEquipped
	}
	if d.minions || d.hiddenDot {
		return VerdictUnclear
	}
	var better, worse bool
	for _, r := range []float64{p.damageChange(d), p.relative(statEHP)} {
		better = better || r >= notableChange
		worse = worse || r <= -notableChange
	}
	switch {
	case better && worse:
		return VerdictTradeOff
	case better:
		return VerdictUpgrade
	case worse:
		return VerdictDowngrade
	default:
		return VerdictSimilar
	}
}

func (p *preview) comparison(d damageStats) SlotComparison {
	s := SlotComparison{
		Slot:              p.Slot,
		Replaces:          p.Replaces,
		Verdict:           p.verdict(d),
		Changes:           []StatChange{},
		RequirementsShort: append([]string{}, p.RequirementsShort...),
		OthersShort:       append([]AttributeShort{}, p.OthersShort...),
		NotCounted:        append([]string{}, p.NotCounted...),
	}
	for _, stat := range append(p.damage(d), otherStats...) {
		if c, ok := p.Delta[stat]; ok {
			s.Changes = append(s.Changes, StatChange{Stat: stat, From: c.From, To: c.To})
		}
	}
	return s
}
