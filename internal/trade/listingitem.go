package trade

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/core"
)

type fetchDetails struct {
	Name           string          `json:"name"`
	TypeLine       string          `json:"typeLine"`
	Rarity         string          `json:"rarity"`
	Identified     *bool           `json:"identified"`
	Corrupted      bool            `json:"corrupted"`
	Properties     []fetchProperty `json:"properties"`
	EnchantMods    []fetchMod      `json:"enchantMods"`
	RuneMods       []fetchMod      `json:"runeMods"`
	ImplicitMods   []fetchMod      `json:"implicitMods"`
	FracturedMods  []fetchMod      `json:"fracturedMods"`
	ExplicitMods   []fetchMod      `json:"explicitMods"`
	CraftedMods    []fetchMod      `json:"craftedMods"`
	DesecratedMods []fetchMod      `json:"desecratedMods"`
}

// fetchProperty's values are `[text, style]` pairs; style 1 is an augmented value.
type fetchProperty struct {
	Name        string              `json:"name"`
	Values      [][2]jsontext.Value `json:"values"`
	DisplayMode int                 `json:"displayMode"`
}

type fetchMod struct {
	Description string `json:"description"`
	Hash        string `json:"hash"`
	Mods        []struct {
		Tier       string `json:"tier"`
		Magnitudes []struct {
			Min string `json:"min"`
			Max string `json:"max"`
		} `json:"magnitudes"`
	} `json:"mods"`
}

// UnmarshalJSONFrom decodes the item. Its details are only for show, so a shape Divvy does not
// know leaves them out instead of failing the price check.
func (i *fetchItem) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}
	type plain fetchItem
	if err := json.Unmarshal(raw, (*plain)(i)); err != nil {
		return err
	}
	var d fetchDetails
	if json.Unmarshal(raw, &d) == nil && d.TypeLine != "" {
		i.Details = d.item()
	}
	return nil
}

func (d *fetchDetails) item() *core.ListingItem {
	item := &core.ListingItem{
		BaseType:     plainText(d.TypeLine),
		Rarity:       core.RarityOther,
		Properties:   []core.Property{},
		Mods:         []core.ListingMod{},
		Corrupted:    d.Corrupted,
		Unidentified: d.Identified != nil && !*d.Identified,
	}
	if d.Name != "" {
		item.Name = new(plainText(d.Name))
	}
	var rarity core.Rarity
	if rarity.UnmarshalText([]byte(strings.ToLower(d.Rarity))) == nil {
		item.Rarity = rarity
	}
	for _, p := range d.Properties {
		if prop, ok := p.property(); ok {
			item.Properties = append(item.Properties, prop)
		}
	}
	for _, m := range slices.Concat(d.EnchantMods, d.RuneMods, d.ImplicitMods, d.FracturedMods, d.ExplicitMods,
		d.CraftedMods, d.DesecratedMods) {
		item.Mods = append(item.Mods, m.mod())
	}
	return item
}

// templatedProperty is the display mode of a name with `{0}` placeholders for its values.
const templatedProperty = 3

func (p *fetchProperty) property() (core.Property, bool) {
	if len(p.Values) == 0 {
		return core.Property{}, false
	}
	prop := core.Property{Name: plainText(p.Name)}
	values := make([]string, len(p.Values))
	for i, v := range p.Values {
		values[i] = plainText(unquote(v[0]))
		prop.Augmented = prop.Augmented || string(v[1]) == "1"
	}
	if p.DisplayMode == templatedProperty {
		for i, v := range values {
			prop.Name = strings.ReplaceAll(prop.Name, "{"+strconv.Itoa(i)+"}", v)
		}
		return prop, true
	}
	prop.Value = strings.Join(values, ", ")
	return prop, true
}

func (m *fetchMod) mod() core.ListingMod {
	text := plainText(m.Description)
	out := core.ListingMod{
		Text:   text,
		StatID: strings.TrimPrefix(m.Hash, "stat."),
		Totals: core.PseudoTotals(text),
		Tiers:  []string{},
		Ranges: m.ranges(),
	}
	for _, part := range m.Mods {
		if part.Tier != "" {
			out.Tiers = append(out.Tiers, part.Tier)
		}
	}
	if core.Templatize(text) == text {
		// "Monsters are Armoured" has a roll, but no number to show it for.
		out.Ranges = []core.ValueRange{}
	}
	if !strings.Contains(text, "-") {
		// "35% reduced ..." rolls in negative numbers but prints them without the sign.
		for i, r := range out.Ranges {
			if r.Max < 0 {
				out.Ranges[i] = core.ValueRange{Min: -r.Max, Max: -r.Min}
			}
		}
	}
	return out
}

func (m *fetchMod) ranges() []core.ValueRange {
	none := []core.ValueRange{}
	if len(m.Mods) == 0 {
		return none
	}
	sum := make([]core.ValueRange, len(m.Mods[0].Magnitudes))
	fixed := true
	for _, part := range m.Mods {
		if len(part.Magnitudes) != len(sum) {
			return none
		}
		for i, r := range part.Magnitudes {
			lo, errLo := strconv.ParseFloat(r.Min, 64)
			hi, errHi := strconv.ParseFloat(r.Max, 64)
			if errLo != nil || errHi != nil {
				return none
			}
			sum[i].Min = round2(sum[i].Min + lo)
			sum[i].Max = round2(sum[i].Max + hi)
			fixed = fixed && r.Min == r.Max
		}
	}
	if fixed {
		return none
	}
	return sum
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// markup is a glossary link in item text: `[Id|shown]` or `[shown]`.
var markup = regexp.MustCompile(`\[(?:[^\[\]|]*\|)?([^\[\]|]*)\]`)

func plainText(s string) string { return markup.ReplaceAllString(s, "$1") }

func unquote(v jsontext.Value) string {
	var s string
	if json.Unmarshal(v, &s) != nil {
		return string(v)
	}
	return s
}
