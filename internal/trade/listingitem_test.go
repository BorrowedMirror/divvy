package trade

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/core"
)

func decodeItem(t *testing.T, raw string) fetchItem {
	t.Helper()
	var i fetchItem
	require.NoError(t, json.Unmarshal([]byte(raw), &i))
	return i
}

func TestListingItemFromRare(t *testing.T) {
	got := decodeItem(t, `{"ilvl":71,"name":"Plague Crown","typeLine":"Skycrown Tiara","rarity":"Rare",
		"identified":true,"corrupted":true,
		"properties":[
			{"name":"Helmet","values":[],"displayMode":0},
			{"name":"[EnergyShield|Energy Shield]","values":[["127",1]],"displayMode":0},
			{"name":"[ElementalDamage|Elemental] Damage","values":[["25-39",4],["1-13",6]],"displayMode":0},
			{"name":"Lasts {0} of {1} Seconds","values":[["4.70",0],[5,0]],"displayMode":3}],
		"runeMods":[{"description":"+18% to [Resistances|Cold Resistance]","domain":"rune","hash":"stat.rune.stat_4220027924"}],
		"explicitMods":[
			{"description":"+163 to maximum Life","domain":"explicit","hash":"stat.explicit.stat_3299347043","mods":[
				{"tier":"P3","magnitudes":[{"min":"120","max":"139"}]},{"tier":"P4","magnitudes":[{"min":"20","max":"25"}]}]},
			{"description":"33% reduced [Attributes|Attribute] Requirements","domain":"explicit","hash":"stat.explicit.stat_3639275092","mods":[
				{"tier":"S1","magnitudes":[{"min":"-35","max":"-30"}]}]},
			{"description":"Adds 2 to 3 [Fire] damage to [Attack|Attacks]","domain":"desecrated","hash":"stat.desecrated.stat_1573130764","mods":[
				{"tier":"P9","magnitudes":[{"min":"1","max":"2"},{"min":"3","max":"3"}]}]}]}`)
	assert.Equal(t, uint32(71), *got.ItemLevel)
	assert.Equal(t, &core.ListingItem{
		Name: new("Plague Crown"), BaseType: "Skycrown Tiara", Rarity: core.RarityRare, Corrupted: true,
		Properties: []core.Property{
			{Name: "Energy Shield", Value: "127", Augmented: true},
			{Name: "Elemental Damage", Value: "25-39, 1-13"},
			{Name: "Lasts 4.70 of 5 Seconds"},
		},
		Mods: []core.ListingMod{
			{
				Text: "+18% to Cold Resistance", StatID: "rune.stat_4220027924",
				Totals: []string{"pseudo.pseudo_total_cold_resistance", "pseudo.pseudo_total_elemental_resistance"},
				Tiers:  []string{}, Ranges: []core.ValueRange{},
			},
			{
				Text: "+163 to maximum Life", StatID: "explicit.stat_3299347043",
				Totals: []string{"pseudo.pseudo_total_life"},
				Tiers:  []string{"P3", "P4"}, Ranges: []core.ValueRange{{Min: 140, Max: 164}},
			},
			{
				Text: "33% reduced Attribute Requirements", StatID: "explicit.stat_3639275092", Totals: []string{},
				Tiers: []string{"S1"}, Ranges: []core.ValueRange{{Min: 30, Max: 35}},
			},
			{
				Text: "Adds 2 to 3 Fire damage to Attacks", StatID: "desecrated.stat_1573130764", Totals: []string{},
				Tiers: []string{"P9"}, Ranges: []core.ValueRange{{Min: 1, Max: 2}, {Min: 3, Max: 3}},
			},
		},
	}, got.Details)
}

func TestListingItemWithoutNameOrKnownRarity(t *testing.T) {
	got := decodeItem(t, `{"name":"","typeLine":"Lost Item","rarity":"Mythic","identified":false}`).Details
	require.NotNil(t, got)
	assert.Nil(t, got.Name)
	assert.Equal(t, core.RarityOther, got.Rarity)
	assert.True(t, got.Unidentified)
}

func TestListingModRangesNeedMatchingNumbers(t *testing.T) {
	for name, mods := range map[string]string{
		"fixed":            `[{"magnitudes":[{"min":"15","max":"15"}]}]`,
		"different counts": `[{"magnitudes":[{"min":"1","max":"2"}]},{"magnitudes":[]}]`,
		"not a number":     `[{"magnitudes":[{"min":"1","max":"x"}]}]`,
	} {
		var m fetchMod
		require.NoError(t, json.Unmarshal([]byte(`{"description":"15% increased Light Radius","mods":`+mods+`}`), &m), name)
		assert.Empty(t, m.mod().Ranges, name)
	}
}

func TestListingModWithoutANumberHasNoRange(t *testing.T) {
	var m fetchMod
	require.NoError(t, json.Unmarshal([]byte(`{"description":"Monsters are Armoured","mods":[
		{"tier":"S1","magnitudes":[{"min":"35","max":"55"}]}]}`), &m))
	got := m.mod()
	assert.Empty(t, got.Ranges)
	assert.Equal(t, []string{"S1"}, got.Tiers)
}

func TestUnknownItemShapeKeepsTheListing(t *testing.T) {
	for _, raw := range []string{
		`{"ilvl":80,"typeLine":"Gold Ring","explicitMods":["+10 to Dexterity"]}`,
		`{"ilvl":80,"typeLine":"Gold Ring","properties":{}}`,
		`{"ilvl":80}`,
	} {
		got := decodeItem(t, raw)
		assert.Equal(t, uint32(80), *got.ItemLevel, raw)
		assert.Nil(t, got.Details, raw)
	}
	var i fetchItem
	require.Error(t, json.Unmarshal([]byte(`{"ilvl":"x"}`), &i))
	require.Error(t, json.Unmarshal([]byte(`{"ilvl":`), &i))
}
