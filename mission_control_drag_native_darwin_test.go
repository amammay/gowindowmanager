//go:build darwin && cgo

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestMCDragFilterCMatchesGo runs the Mission Control drag table through the C copy
// that the active tap calls, so the two rules cannot drift apart. The C state is
// reset at each scenario's first case, with the same parameters as the Go mirror.
func TestMCDragFilterCMatchesGo(t *testing.T) {
	var goFilter *mcDragFilter
	for _, c := range mcDragSequence {
		if c.reset {
			goFilter = newMCDragFilter(25, 250)
			nativeMCFilterReset(25, 250)
		}
		goY, goMoved := goFilter.Step(c.kind, c.y, c.deltaY, c.minY, c.nowMs)
		cY, cMoved := nativeMCFilterStep(c.kind, c.y, c.deltaY, c.minY, c.nowMs)
		assert.Falsef(t, cY != goY || cMoved != goMoved, "%s: C returned (%v, %v); Go returned (%v, %v)", c.name, cY, cMoved, goY, goMoved)
		assert.Falsef(t, cY != c.wantY || cMoved != c.wantMoved, "%s: C returned (%v, %v); want (%v, %v)", c.name, cY, cMoved, c.wantY, c.wantMoved)
	}
	nativeMCFilterReset(25, 250)
}
