package core

// ListingItem is the item behind a trade listing, as the trade site describes it.
type ListingItem struct {
	// Name of a rare or unique; nil for other items, which only have a BaseType.
	Name *string `json:"name"`
	// BaseType is the type line; for a magic item it includes the affix names.
	BaseType     string       `json:"base_type"`
	Rarity       Rarity       `json:"rarity"`
	Properties   []Property   `json:"properties"`
	Mods         []ListingMod `json:"mods"`
	Corrupted    bool         `json:"corrupted"`
	Unidentified bool         `json:"unidentified"`
}

// ListingMod is one stat of a [ListingItem]: the sum of every mod that grants it.
type ListingMod struct {
	Text string `json:"text"`
	// Trade stat id, e.g. `explicit.stat_3299347043`.
	StatID string `json:"stat_id"`
	// Totals are the pseudo stats this one counts towards, e.g. `pseudo.pseudo_total_life`.
	Totals []string `json:"totals"`
	// Tiers of the summed mods as the trade site prints them, e.g. `P3` for a prefix.
	Tiers []string `json:"tiers"`
	// Ranges are the summed roll ranges, one per value; empty when unknown or fixed.
	Ranges []ValueRange `json:"ranges"`
}

// PseudoTotals returns the ids of the pseudo stats a mod counts towards.
func PseudoTotals(text string) []string {
	ids := []string{}
	for _, c := range contributions(Templatize(text), ItemClass{}) {
		ids = append(ids, c.p.id)
	}
	return ids
}
