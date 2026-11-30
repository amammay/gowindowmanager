package textutil

import (
	"cmp"
	"strings"
	"unicode/utf8"
)

// NaturalCompare orders a and b case-insensitively, comparing each run of ASCII
// digits by its numeric value so that "Window 2" sorts before "Window 10". A digit
// run sorts before a non-digit character at the same position. It returns -1, 0 or
// 1, and is the fallback for localizedStandardCompare on builds without cgo.
func NaturalCompare(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		digitA, digitB := isASCIIDigit(a[0]), isASCIIDigit(b[0])
		switch {
		case digitA && digitB:
			var runA, runB string
			runA, a = splitDigitRun(a)
			runB, b = splitDigitRun(b)
			if c := compareDigitRuns(runA, runB); c != 0 {
				return c
			}
		case digitA != digitB:
			if digitA {
				return -1
			}
			return 1
		default:
			runeA, sizeA := utf8.DecodeRuneInString(a)
			runeB, sizeB := utf8.DecodeRuneInString(b)
			if c := cmp.Compare(runeA, runeB); c != 0 {
				return c
			}
			a, b = a[sizeA:], b[sizeB:]
		}
	}
	// The string that runs out first is the shorter one, so it sorts first.
	return cmp.Compare(len(a), len(b))
}

func isASCIIDigit(c byte) bool { return '0' <= c && c <= '9' }

// splitDigitRun returns the leading run of digits in s and the rest of s.
func splitDigitRun(s string) (string, string) {
	i := 0
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

// compareDigitRuns compares two digit runs by value without parsing them, so runs
// longer than a uint64 cannot overflow. Runs of equal value compare equal.
func compareDigitRuns(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if c := cmp.Compare(len(a), len(b)); c != 0 {
		return c
	}
	return cmp.Compare(a, b)
}
