package textutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestASCIICaseLeavesOtherBytesAlone(t *testing.T) {
	// The long s (U+017F) and dotted I (U+0130) must not fold into ASCII letters.
	assert.Equal(t, "rect-ſ İ 1", ASCIILower("RECT-ſ İ 1"))
	assert.Equal(t, "RECT-ſ İ 1", ASCIIUpper("rect-ſ İ 1"))
	assert.Equal(t, "", ASCIILower(""))
	assert.Equal(t, "", ASCIIUpper(""))
}
