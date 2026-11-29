package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// settleReadFake counts frame reads made after its write.
type settleReadFake struct {
	achievedFake
	written      bool
	readsAfter   int
	appliedCount int
}

func (f *settleReadFake) Frame() Rect {
	if f.written {
		f.readsAfter++
	}
	return f.frame
}
func (f *settleReadFake) Apply(r Rect) error {
	_, err := f.ApplyAchieved(r)
	return err
}
func (f *settleReadFake) ApplyAchieved(r Rect) (Rect, error) {
	f.written = true
	f.appliedCount++
	f.frame = r
	return r, nil
}
func (f *settleReadFake) Same(other historyWindow) bool { return other == historyWindow(f) }

// TestPlacementWithoutCleanupReadsNoSettledFrame ports upstream 2.0.5 (60a78e0): only a
// cooperative cleanup can move the window after its write, so a placement without one
// keeps the frame its own write read back, with no further window read.
func TestPlacementWithoutCleanupReadsNoSettledFrame(t *testing.T) {
	w := &settleReadFake{achievedFake: achievedFake{frame: Rect{100, 100, 600, 500}}}
	s := &actionSession{
		open:     func() (historyWindow, error) { return w, nil },
		displays: func() ([]Display, int, error) { return twoSizeWarningDisplays[:1], 0, nil },
	}
	mustPerform(t, s, "left-half")
	if w.appliedCount != 1 {
		require.FailNowf(t, "test failure", "writes = %d; want 1", w.appliedCount)
	}
	if w.readsAfter != 0 {
		require.FailNowf(t, "test failure", "frame read %d times after the write; want 0", w.readsAfter)
	}
	if len(s.states) != 1 || s.states[0].lastFrame != (Rect{0, 25, 600, 775}) {
		require.FailNowf(t, "test failure", "recorded frame = %+v; want the written left half", s.states)
	}
}
