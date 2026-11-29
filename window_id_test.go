package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveWindowIDRealIDWins(t *testing.T) {
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read when the real ID exists")
		return nil
	}
	id, ok := resolveWindowID(42, true, 7, Rect{1, 2, 3, 4}, true, list, 99, true)
	require.Falsef(t, !ok || id != 42, "real ID: got %d, %v", id, ok)
}

func TestResolveWindowIDListMatch(t *testing.T) {
	frame := Rect{X: 10, Y: 20, Width: 300, Height: 400}
	list := func() []spaceWindowRecord {
		return []spaceWindowRecord{
			{id: 5, pid: 8, frame: frame},
			{id: 6, pid: 7, frame: Rect{X: 1, Y: 1, Width: 1, Height: 1}},
			{id: 9, pid: 7, frame: frame},
		}
	}
	id, ok := resolveWindowID(0, false, 7, frame, true, list, 0, false)
	require.Falsef(t, !ok || id != 9, "list match: got %d, %v; want 9 (first record of pid 7 with the frame)", id, ok)
}

func TestResolveWindowIDFirstMatchWins(t *testing.T) {
	frame := Rect{X: 0, Y: 0, Width: 100, Height: 100}
	list := func() []spaceWindowRecord {
		return []spaceWindowRecord{{id: 11, pid: 3, frame: frame}, {id: 12, pid: 3, frame: frame}}
	}
	id, ok := resolveWindowID(0, false, 3, frame, true, list, 0, false)
	require.Falsef(t, !ok || id != 11, "first match: got %d, %v; want 11", id, ok)
}

func TestResolveWindowIDFrameMismatchFallsThroughToDerived(t *testing.T) {
	frame := Rect{X: 10, Y: 20, Width: 300, Height: 400}
	list := func() []spaceWindowRecord {
		return []spaceWindowRecord{{id: 9, pid: 7, frame: Rect{X: 10.5, Y: 20, Width: 300, Height: 400}}}
	}
	id, ok := resolveWindowID(0, false, 7, frame, true, list, 0x1234, true)
	if !ok || id != derivedWindowID(0x1234) || !isDerivedWindowID(id) {
		require.FailNowf(t, "test failure", "frame off by 0.5: got %#x, %v; want derived %#x", id, ok, derivedWindowID(0x1234))
	}
}

func TestResolveWindowIDPIDZeroSkipsList(t *testing.T) {
	frame := Rect{X: 1, Y: 1, Width: 2, Height: 2}
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read without a pid")
		return nil
	}
	id, ok := resolveWindowID(0, false, 0, frame, true, list, 5, true)
	require.Falsef(t, !ok || id != derivedWindowID(5), "pid 0: got %#x, %v", id, ok)
}

func TestResolveWindowIDNoFrameNoIDUsesNothing(t *testing.T) {
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read without a frame")
		return nil
	}
	{
		id, ok := resolveWindowID(0, false, 7, Rect{}, false, list, 5, true)
		require.Falsef(t, ok || id != 0, "no frame: got %#x, %v; want none", id, ok)
	}
}

func TestResolveWindowIDNullFrameHasNoDerivedID(t *testing.T) {
	null := coopNullRect()
	{
		id, ok := resolveWindowID(0, false, 0, null, true, nil, 5, true)
		require.Falsef(t, ok, "null frame: got %#x; want none", id)
	}
}

func TestResolveWindowIDNoHashNoDerivedID(t *testing.T) {
	frame := Rect{X: 1, Y: 1, Width: 2, Height: 2}
	{
		id, ok := resolveWindowID(0, false, 0, frame, true, nil, 0, false)
		require.Falsef(t, ok, "no hash: got %#x; want none", id)
	}
}

func TestResolveWindowIDNilListIsSafe(t *testing.T) {
	frame := Rect{X: 1, Y: 1, Width: 2, Height: 2}
	{
		id, ok := resolveWindowID(0, false, 7, frame, true, nil, 5, true)
		require.Falsef(t, !ok || id != derivedWindowID(5), "nil list: got %#x, %v", id, ok)
	}
}

func TestDerivedWindowIDHighBit(t *testing.T) {
	for _, hash := range []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 0xdeadbeef} {
		id := derivedWindowID(hash)
		require.Falsef(t, id&0x80000000 == 0 || !isDerivedWindowID(id), "hash %#x: id %#x lacks the high bit", hash, id)
	}
	require.False(t, isDerivedWindowID(12345) || isDerivedWindowID(0x7fffffff), "real-looking IDs must not read as derived")
}

func TestDerivedWindowIDTruncatesHash(t *testing.T) {
	{
		got := derivedWindowID(0x1_2345_6789)
		require.Equalf(t, uint32(0xa3456789), got, "truncation: got %#x, want 0xa3456789", got)
	}
	{
		got := derivedWindowID(0xffff_ffff_ffff_ffff)
		require.Equalf(t, uint32(0xffffffff), got, "all ones: got %#x, want 0xffffffff", got)
	}
}

func TestResolveWindowIDsBatchReadsListOnce(t *testing.T) {
	frame := Rect{X: 0, Y: 0, Width: 50, Height: 50}
	reads := 0
	list := func() []spaceWindowRecord {
		reads++
		return []spaceWindowRecord{{id: 77, pid: 4, frame: frame}}
	}
	inputs := []windowIDInput{
		{ID: 0, PID: 4, Frame: frame, Hash: 1, HasHash: true},
		{ID: 0, PID: 4, Frame: Rect{X: 9, Y: 9, Width: 9, Height: 9}, Hash: 2, HasHash: true},
		{ID: 31, PID: 4, Frame: frame},
		{ID: 0, PID: 0, Frame: frame},
	}
	got := resolveWindowIDs(inputs, list)
	want := []uint32{77, derivedWindowID(2), 31, 0}
	require.Equalf(t, 1, reads, "list read %d times; want 1", reads)
	for i := range want {
		if got[i] != want[i] {
			require.FailNowf(t, "test failure", "entry %d: got %#x, want %#x", i, got[i], want[i])
		}
	}
}

func TestResolveWindowIDsNoListReadWhenAllReal(t *testing.T) {
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read when every window has a real ID")
		return nil
	}
	got := resolveWindowIDs([]windowIDInput{{ID: 3, PID: 1}, {ID: 4, PID: 2}}, list)
	require.Falsef(t, got[0] != 3 || got[1] != 4, "real IDs: got %v", got)
}

// derivedIDWindow reports a derived stand-in identifier, as focusedWindow does when
// macOS vends no CGWindowID, with a process ID and frame.
type derivedIDWindow struct {
	*spaceFakeWindow
	derived uint32
}

func (w *derivedIDWindow) windowID() (uint32, bool) { return w.derived, true }

func TestWindowsOnCurrentSpaceDerivedIDIsNotAnID(t *testing.T) {
	frame := Rect{X: 0, Y: 0, Width: 100, Height: 100}
	// The on-screen record has the window's process and frame but a real ID, so the
	// tolerant pid and frame match keeps the window, as it does for an ID-less window.
	visible := []spaceWindowRecord{{id: 500, pid: 9, frame: frame}}
	state := fakeState("derived", frame)
	base := &spaceFakeWindow{fakeWindow: &fakeWindow{state: state, snapshot: frame}, id: 0, pid: 9, visible: visible, listable: true}
	window := &derivedIDWindow{spaceFakeWindow: base, derived: derivedWindowID(0xabc)}
	kept := windowsOnCurrentSpace([]historyWindow{window}, nil, visible)
	require.Lenf(t, kept, 1, "derived-ID window kept %d times; want 1", len(kept))
}
