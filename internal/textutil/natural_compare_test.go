package textutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNaturalCompareOrdersDigitRunsByValue(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"Window 2", "Window 10", -1},
		{"Window 10", "Window 2", 1},
		{"window", "Window", 0},
		{"a1b2", "a1b10", -1},
		{"abc", "abd", -1},
		{"", "a", -1},
		{"a", "", 1},
		{"", "", 0},
		{"x9", "x10", -1},
		{"x10", "x100", -1},
		{"1a", "aa", -1},
		{"x99999999999999999999", "x100000000000000000000", -1},
		{"x007", "x7", 0},
	}
	for _, c := range cases {
		t.Run(c.a, func(t *testing.T) {
			{
				got := NaturalCompare(c.a, c.b)
				assert.Equalf(t, c.want, got, "NaturalCompare(%q, %q) = %d; want %d", c.a, c.b, got, c.want)
			}
		})
	}
}
