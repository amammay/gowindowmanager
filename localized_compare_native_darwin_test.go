//go:build darwin && cgo

package main

import (
	"testing"

	"github.com/amammay/gowindowmanager/internal/textutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalizedStandardCompareNativeOrdersDigitRunsByValue(t *testing.T) {
	{
		got := localizedStandardCompare("Window 2", "Window 10")
		require.Equalf(t, -1, got, "localizedStandardCompare(Window 2, Window 10) = %d; want -1", got)
	}
	{
		got := localizedStandardCompare("Window 10", "Window 2")
		require.Equalf(t, 1, got, "localizedStandardCompare(Window 10, Window 2) = %d; want 1", got)
	}
}

// Foundation ignores case for the order of different letters, so "apple" sorts
// before "Banana" as it would in lowercase. It does not treat case-only differences
// as equal: "window" sorts before "Window", so those pairs are not checked here.
func TestLocalizedStandardCompareNativeIgnoresCase(t *testing.T) {
	{
		got := localizedStandardCompare("apple", "Banana")
		require.Equalf(t, -1, got, "localizedStandardCompare(apple, Banana) = %d; want -1", got)
	}
	{
		got := localizedStandardCompare("Window 10", "window 2")
		require.Equalf(t, 1, got, "localizedStandardCompare(Window 10, window 2) = %d; want 1", got)
	}
}

// Foundation and textutil.NaturalCompare agree in sign on these ASCII cases. A case where
// they differ should be reported and examined rather than forced to agree.
func TestLocalizedStandardCompareNativeAgreesWithNaturalCompare(t *testing.T) {
	pairs := [][2]string{
		{"Window 2", "Window 10"},
		{"a1b2", "a1b10"},
		{"abc", "abd"},
		{"", "a"},
		{"x9", "x10"},
		{"x10", "x100"},
		{"1a", "aa"},
		{"x99999999999999999999", "x100000000000000000000"},
	}
	sign := func(n int) int {
		switch {
		case n < 0:
			return -1
		case n > 0:
			return 1
		}
		return 0
	}
	for _, p := range pairs {
		native := sign(localizedStandardCompare(p[0], p[1]))
		natural := sign(textutil.NaturalCompare(p[0], p[1]))
		if native != natural {
			assert.Failf(t, "test failure", "localizedStandardCompare(%q, %q) sign %d; textutil.NaturalCompare sign %d", p[0], p[1], native, natural)
		}
	}
}
