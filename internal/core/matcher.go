package core

// Maps parsed modifiers to trade stat ids.
//
// Matching works on templates: every number in a modifier line is replaced by `#`
// ([Templatize]) and looked up through [Catalog.StatsByTemplate]. When several stats
// share a template the matcher prefers the `(Local)` variant on weapons and armour and
// the global one elsewhere. Crafted / fractured / desecrated / sanctified lines fall back
// to the explicit stat when the catalog has no dedicated kind.

import (
	"regexp"
	"slices"
	"strings"
)

// numberRe matches numbers, optionally with thousands separators and decimals (`1,043`,
// `4.40`), with Unicode digits.
var numberRe = regexp.MustCompile(reDigit + `{1,3}(?:,` + reDigit + `{3})+(?:\.` + reDigit + `+)?|` + reDigit + `+(?:\.` + reDigit + `+)?`)

// Templatize replaces every number in line with `#` (keeping `+`/`-` signs as text),
// matching trade templates.
func Templatize(line string) string {
	return numberRe.ReplaceAllLiteralString(strings.TrimSpace(line), "#")
}

func extractValues(line string) []float64 {
	// The values are unsigned: signs stay in the template.
	out := []float64{}
	for _, m := range numberRe.FindAllString(line, -1) {
		if v, ok := parseFloat(strings.ReplaceAll(m, ",", "")); ok {
			out = append(out, v)
		}
	}
	return out
}

// MatchStats fills StatID on every modifier of item that catalog can match (nil when it
// cannot).
//
// It also resolves the base type of magic items (whose single header line carries the
// affix names): when the catalog finds a base inside the line, the full line moves to Name
// and BaseType becomes the bare base. Negated matches (e.g. a "reduced" line matched to an
// "increased" stat) flip the sign of the values.
func MatchStats(item *ParsedItem, catalog Catalog) {
	if item.Rarity == RarityMagic && item.Name == nil {
		if base := catalog.BaseInMagicName(item.BaseType); base != nil && base.Name != item.BaseType {
			item.Name = new(item.BaseType)
			item.BaseType = base.Name
		}
	}
	m := matcher{catalog: catalog, item: item, local: prefersLocal(item.Class)}
	m.joinLines()
	for i := range item.Modifiers {
		mod := &item.Modifiers[i]
		mod.altStatIDs, mod.fixed = nil, nil
		match, ok := m.matchOne(mod.Template, mod)
		if !ok {
			if plural, index, found := pluraliseAdditional(mod.Template); found {
				if match, ok = m.matchOne(plural, mod); ok {
					// "an additional Arrow" carries an implicit value of 1.
					mod.Values = slices.Insert(mod.Values, min(index, len(mod.Values)), 1.0)
				}
			}
		}
		if !ok {
			mod.StatID = nil
			continue
		}
		mod.StatID = new(match.Stat.ID)
		mod.fixed = fixedNumbers(match.Stat, mod)
		if match.Negate {
			for j := range mod.Values {
				mod.Values[j] = -mod.Values[j]
			}
		}
	}
}

type matcher struct {
	catalog Catalog
	item    *ParsedItem
	// local: the item prefers the `(Local)` variants of stats (weapons and armour).
	local bool
}

// maxStatLines is the most lines a trade stat has.
const maxStatLines = 4

// joinLines makes one modifier of neighbouring lines that are a single trade stat, such as
// `50% increased Rarity of Items found` / `Your other Modifiers to Rarity of Items found do
// not apply`: the item text does not mark where a modifier ends.
func (m *matcher) joinLines() {
	if m.item.Class.Kind == ClassWaystone {
		// The saved waystone warnings are keyed by the template of a single line.
		return
	}
	for i := 0; i < len(m.item.Modifiers); i++ {
		mods := m.item.Modifiers[i:]
		for n := min(maxStatLines, len(mods)); n > 1; n-- {
			joined, ok := joinModifiers(mods[:n])
			if !ok {
				continue
			}
			if _, ok := m.matchOne(joined.Template, &joined); ok {
				m.item.Modifiers = slices.Replace(m.item.Modifiers, i, i+n, joined)
				break
			}
		}
	}
}

func joinModifiers(mods []Modifier) (Modifier, bool) {
	out := mods[0]
	out.Values = slices.Clone(out.Values)
	if out.Advanced != nil {
		out.Advanced = new(*out.Advanced)
		out.Advanced.Ranges = slices.Clone(out.Advanced.Ranges)
	}
	for _, next := range mods[1:] {
		if next.Kind != out.Kind {
			return Modifier{}, false
		}
		out.Text += "\n" + next.Text
		out.Template += "\n" + next.Template
		out.Values = append(out.Values, next.Values...)
		if out.Advanced != nil && next.Advanced != nil {
			out.Advanced.Ranges = append(out.Advanced.Ranges, next.Advanced.Ranges...)
		}
	}
	return out, true
}

func (m *matcher) matchOne(template string, mod *Modifier) (StatMatch, bool) {
	candidates := m.candidates(template, mod.Kind)
	if len(candidates) == 0 {
		if rest, ok := strings.CutPrefix(template, "-"); ok {
			// `-#% to Fire Resistance` is listed as `+#% to Fire Resistance` with negative values.
			candidates = m.candidates("+"+rest, mod.Kind)
			for i := range candidates {
				candidates[i].Negate = !candidates[i].Negate
			}
		}
	}
	switch len(candidates) {
	case 0:
		return StatMatch{}, false
	case 1:
		return candidates[0], true
	}
	return m.breakTie(candidates, template, mod), true
}

func (m *matcher) candidates(template string, kind ModKind) []StatMatch {
	if m.local {
		if locals := m.lookup(template+" (Local)", kind); len(locals) > 0 {
			return locals
		}
	}
	return m.lookup(template, kind)
}

func (m *matcher) lookup(template string, kind ModKind) []StatMatch {
	found := slices.Clone(m.catalog.StatsByTemplate(template, kind))
	if len(found) > 0 {
		return found
	}
	switch kind {
	case ModCrafted, ModFractured, ModDesecrated, ModSanctified:
		return slices.Clone(m.catalog.StatsByTemplate(template, ModExplicit))
	default:
		return nil
	}
}

func (m *matcher) breakTie(candidates []StatMatch, template string, mod *Modifier) StatMatch {
	// A deterministic choice: the stats that fit the item, then exact text, then the
	// local/global variant fitting the item, then the lowest id. The rest become altStatIDs.
	localText := template + " (Local)"
	narrow := func(keep func(*StatDef) bool) {
		if slices.ContainsFunc(candidates, func(c StatMatch) bool { return keep(c.Stat) }) {
			candidates = slices.DeleteFunc(candidates, func(c StatMatch) bool { return !keep(c.Stat) })
		}
	}
	narrow(func(s *StatDef) bool { return fits(s, m.item, mod) })
	narrow(func(s *StatDef) bool { return sameNumbers(s, mod) })
	narrow(func(s *StatDef) bool {
		text, _ := cutLabel(s.Text)
		return text == template || text == localText
	})
	narrow(func(s *StatDef) bool { return isLocal(s) == m.local })
	slices.SortStableFunc(candidates, func(a, b StatMatch) int { return strings.Compare(a.Stat.ID, b.Stat.ID) })
	best := candidates[0]
	for _, c := range candidates[1:] {
		if c.Stat.ID != best.Stat.ID && c.Negate == best.Negate {
			mod.altStatIDs = append(mod.altStatIDs, c.Stat.ID)
		}
	}
	return best
}

// singularRe is `\b(?:an|a) (?:additional )?([A-Z][A-Za-z]*)\b` without the word
// boundaries, which are Unicode-aware and so checked by hand in [findSingular] (Go's `\b`
// is ASCII-only).
var singularRe = regexp.MustCompile(`^(?:an|a) (?:additional )?([A-Z][A-Za-z]*)`)

// singularMatch is a match of [singularRe] in a template: the whole phrase and the noun,
// as byte offsets.
type singularMatch struct {
	start, end         int
	nounStart, nounEnd int
}

func findSingular(s string) (singularMatch, bool) {
	// After the greedy ASCII noun no shorter match can satisfy the trailing word boundary
	// (the next character would be an ASCII letter), so one anchored attempt per start
	// suffices.
	for i := range len(s) {
		if s[i] != 'a' || wordBefore(s, i) {
			continue
		}
		m := singularRe.FindStringSubmatchIndex(s[i:])
		if m == nil || wordAt(s, i+m[1]) {
			continue
		}
		return singularMatch{i + m[0], i + m[1], i + m[2], i + m[3]}, true
	}
	return singularMatch{}, false
}

func pluraliseAdditional(template string) (string, int, bool) {
	// `an additional Arrow` / `a Projectile` -> `# additional Arrows`, plus the index of the
	// inserted `#` among the template's placeholders.
	m, ok := findSingular(template)
	if !ok {
		return "", 0, false
	}
	noun := template[m.nounStart:m.nounEnd]
	index := strings.Count(template[:m.start], "#")
	plural := template[:m.start] + "# additional " + noun + "s" + template[m.end:]
	return plural, index, true
}

// unmarkedLocalStats are local stats the trade API does not mark with "(Local)": they
// share their text with a global stat, so text alone cannot tell them apart. Matched by
// the stat hash after the group prefix (`explicit.`, `desecrated.`, `fractured.`, `rune.`
// ...). Verified against live trade2 searches on 2026-11-06, e.g. `#% increased Spirit`:
// `stat_3984865854` is on 10000+ sceptres, `stat_1416406066` on none.
var unmarkedLocalStats = []string{"stat_3984865854"}

func isLocal(stat *StatDef) bool {
	if strings.HasSuffix(stat.Text, "(Local)") {
		return true
	}
	_, hash, ok := strings.Cut(stat.ID, ".")
	return ok && slices.Contains(unmarkedLocalStats, hash)
}

func prefersLocal(class ItemClass) bool {
	// Weapons and armour pieces use local variants of damage / defence stats.
	switch class.Kind {
	case ClassWeapon, ClassBodyArmour, ClassHelmet, ClassGloves, ClassBoots, ClassShield, ClassBuckler, ClassFocus:
		return true
	default:
		return false
	}
}
