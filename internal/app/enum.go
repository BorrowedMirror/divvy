package app

import (
	"fmt"
	"slices"
)

func parseEnum[T ~string](dst *T, text []byte, values ...T) error {
	v := T(text)
	if !slices.Contains(values, v) {
		return fmt.Errorf("unknown %T %q", v, text)
	}
	*dst = v
	return nil
}
