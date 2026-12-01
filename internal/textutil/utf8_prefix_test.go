package textutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUTF8PrefixCutsBetweenCharacters(t *testing.T) {
	for _, c := range []struct {
		value string
		limit int
		want  string
	}{
		{"abc", 5, "abc"},
		{"abc", 2, "ab"},
		{"a窓b", 4, "a窓"},
		{"a窓b", 3, "a"},
		{"a窓b", 2, "a"},
		{"窓", 0, ""},
		{"abc", -1, ""},
		// A name already cut inside a character, as snprintf leaves it.
		{"ab\xe7\xaa", 255, "ab"},
		{"\xffab", 1, "a"},
	} {
		t.Run(c.value, func(t *testing.T) {
			{
				got := UTF8Prefix(c.value, c.limit)
				assert.Equalf(t, c.want, got, "UTF8Prefix(%q, %d) = %q, want %q", c.value, c.limit, got, c.want)
			}
		})
	}
}
