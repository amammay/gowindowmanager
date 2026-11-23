package main

import "testing"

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
		if got := naturalCompare(c.a, c.b); got != c.want {
			t.Errorf("naturalCompare(%q, %q) = %d; want %d", c.a, c.b, got, c.want)
		}
	}
}
