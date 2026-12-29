package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPseudoTotals(t *testing.T) {
	assert.Equal(t, []string{"pseudo.pseudo_total_life"}, PseudoTotals("+97 to maximum Life"))
	assert.ElementsMatch(t,
		[]string{"pseudo.pseudo_total_fire_resistance", "pseudo.pseudo_total_elemental_resistance"},
		PseudoTotals("+19% to Fire Resistance"))
	assert.Equal(t, []string{}, PseudoTotals("15% increased Light Radius"), "encoded as [], not null")
}
