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
	id, ok := resolveWindowID(windowIDInput{ID: 42, PID: 7, Frame: Rect{1, 2, 3, 4}, HasFrame: true, Hash: 99, HasHash: true}, list)
	require.True(t, ok, "real ID unavailable")
	require.Equal(t, uint32(42), id)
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
	id, ok := resolveWindowID(windowIDInput{PID: 7, Frame: frame, HasFrame: true}, list)
	require.True(t, ok, "list match unavailable")
	require.Equal(t, uint32(9), id, "first record of pid 7 with the frame")
}

func TestResolveWindowIDFirstMatchWins(t *testing.T) {
	frame := Rect{X: 0, Y: 0, Width: 100, Height: 100}
	list := func() []spaceWindowRecord {
		return []spaceWindowRecord{{id: 11, pid: 3, frame: frame}, {id: 12, pid: 3, frame: frame}}
	}
	id, ok := resolveWindowID(windowIDInput{PID: 3, Frame: frame, HasFrame: true}, list)
	require.True(t, ok, "first match unavailable")
	require.Equal(t, uint32(11), id)
}

func TestResolveWindowIDFrameMismatchFallsThroughToDerived(t *testing.T) {
	frame := Rect{X: 10, Y: 20, Width: 300, Height: 400}
	list := func() []spaceWindowRecord {
		return []spaceWindowRecord{{id: 9, pid: 7, frame: Rect{X: 10.5, Y: 20, Width: 300, Height: 400}}}
	}
	id, ok := resolveWindowID(windowIDInput{PID: 7, Frame: frame, HasFrame: true, Hash: 0x1234, HasHash: true}, list)
	if !ok || id != derivedWindowID(0x1234) || !isDerivedWindowID(id) {
		t.Fatalf("frame off by 0.5: got %#x, %v; want derived %#x", id, ok, derivedWindowID(0x1234))
	}
}

func TestResolveWindowIDPIDZeroSkipsList(t *testing.T) {
	frame := Rect{X: 1, Y: 1, Width: 2, Height: 2}
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read without a pid")
		return nil
	}
	id, ok := resolveWindowID(windowIDInput{Frame: frame, HasFrame: true, Hash: 5, HasHash: true}, list)
	require.True(t, ok, "pid 0 derived ID unavailable")
	require.Equal(t, derivedWindowID(5), id)
}

func TestResolveWindowIDNoFrameNoIDUsesNothing(t *testing.T) {
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read without a frame")
		return nil
	}
	{
		id, ok := resolveWindowID(windowIDInput{PID: 7, Hash: 5, HasHash: true}, list)
		require.False(t, ok, "no frame resolved")
		require.Zero(t, id)
	}
}

func TestResolveWindowIDNullFrameHasNoDerivedID(t *testing.T) {
	null := coopNullRect()
	id, ok := resolveWindowID(windowIDInput{Frame: null, HasFrame: true, Hash: 5, HasHash: true}, nil)
	require.False(t, ok, "null frame: got %#x; want none", id)
}

func TestResolveWindowIDNoHashNoDerivedID(t *testing.T) {
	frame := Rect{X: 1, Y: 1, Width: 2, Height: 2}
	id, ok := resolveWindowID(windowIDInput{Frame: frame, HasFrame: true}, nil)
	require.False(t, ok, "no hash: got %#x; want none", id)
}

func TestResolveWindowIDNilListIsSafe(t *testing.T) {
	frame := Rect{X: 1, Y: 1, Width: 2, Height: 2}
	id, ok := resolveWindowID(windowIDInput{PID: 7, Frame: frame, HasFrame: true, Hash: 5, HasHash: true}, nil)
	require.True(t, ok, "nil list derived ID unavailable")
	require.Equal(t, derivedWindowID(5), id)
}

func TestDerivedWindowIDHighBit(t *testing.T) {
	for _, hash := range []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 0xdeadbeef} {
		id := derivedWindowID(hash)
		require.Truef(t, isDerivedWindowID(id), "hash %#x: id %#x is not derived", hash, id)
		require.NotZero(t, id&0x80000000)
	}
	if isDerivedWindowID(12345) || isDerivedWindowID(0x7fffffff) {
		t.Fatal("real-looking IDs must not read as derived")
	}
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
		{PID: 4, Frame: frame, HasFrame: true, Hash: 1, HasHash: true},
		{PID: 4, Frame: Rect{X: 9, Y: 9, Width: 9, Height: 9}, HasFrame: true, Hash: 2, HasHash: true},
		{ID: 31, PID: 4, Frame: frame, HasFrame: true},
		{Frame: frame, HasFrame: true},
	}
	got := resolveWindowIDs(inputs, list)
	want := []uint32{77, derivedWindowID(2), 31, 0}
	require.Equalf(t, 1, reads, "list read %d times; want 1", reads)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry %d: got %#x, want %#x", i, got[i], want[i])
		}
	}
}

func TestResolveWindowIDsNoListReadWhenAllReal(t *testing.T) {
	list := func() []spaceWindowRecord {
		require.FailNow(t, "list must not be read when every window has a real ID")
		return nil
	}
	got := resolveWindowIDs([]windowIDInput{{ID: 3, PID: 1}, {ID: 4, PID: 2}}, list)
	require.Equal(t, []uint32{3, 4}, got)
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
