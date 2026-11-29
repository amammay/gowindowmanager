package main

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFFConstrainedFirstPlacementTracksRestoreFrame(t *testing.T) {
	orig := Rect{10, 10, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	w := ffWin("a", orig)
	w.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	{
		err := s.Perform("left-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error at %+v", err, constrained)
	}
	wantFrame(t, w, constrained, "constrained window")
	// Upstream records the restore frame before the write, so restore works.
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "constrained first placement tracked %d windows, want 1", len(s.states))
	}
	ffAssertCloses(t, b, []int{0})
	mustPerform(t, s, "restore")
	wantFrame(t, w, orig, "restore")
	ffAssertCloses(t, b, []int{0, 1})
}

// A constrained (app-enforced) write on a tracked window moves the window but
// returns an error. The next placement sees that moved frame, which is ours, and
// must not rebase restoreFrame onto it. Restore returns the pre-session frame.
func TestFFConstrainedTrackedPlacementDoesNotRebaseRestore(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)
	a.script = ffConstrainRefusedRealign(constrained)
	{
		err := s.Perform("right-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error at %+v", err, constrained)
	}
	ffAssertStatesExceptMarker(t, s, before, constrained)
	mustPerform(t, s, "left-half", "restore")
	wantFrame(t, a, orig, "restore after constrained failure")
	s.Close()
}

// ffConstrainRefusedRealign scripts a constrained write whose realignment write the
// application refuses. Realignment then leaves the constrained error as the reported
// failure, which these tests cover; the refused write leaves the frame unchanged.
func ffConstrainRefusedRealign(frame Rect) []ffApply {
	return []ffApply{{kind: ffConstrain, frame: frame}, {kind: ffReject, err: errFFReject}}
}

// ffIsConstrained reports whether err is a constrained placement error whose Actual frame is want.
func ffIsConstrained(err error, want Rect) bool {
	var ce *constrainedPlacementError
	return errors.As(err, &ce) && ce.Actual == want
}

// ffAssertStatesExceptMarker asserts every history field matches before, except the
// constrained marker, which must now be valid at marker.
func ffAssertStatesExceptMarker(t *testing.T, s *actionSession, before []historyState, marker Rect) {
	t.Helper()
	after := ffSnapshot(s)
	require.Lenf(t, after, len(before), "tracked %d windows, want %d", len(after), len(before))
	for i := range after {
		if !after[i].constrainedValid || after[i].constrainedFrame != marker {
			require.FailNowf(t, "test failure", "marker valid=%v frame=%+v, want valid at %+v", after[i].constrainedValid, after[i].constrainedFrame, marker)
		}
		after[i].constrainedValid = false
		after[i].constrainedFrame = Rect{}
	}
	require.Equalf(t, after, before, "history changed by constrained failure beyond the marker:\nbefore=%+v\nafter =%+v", before, after)
}

// ffMarker returns the marker of the single tracked window.
func ffMarker(t *testing.T, s *actionSession) (Rect, bool) {
	t.Helper()
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "tracked %d windows, want 1", len(s.states))
	}
	return s.states[0].constrainedFrame, s.states[0].constrainedValid
}

// (a) A constrained failure, then a genuine user move to a third frame: the next
// placement rebases restoreFrame onto the user's frame, as before this change.
func TestFFConstrainedFailureThenUserMoveRebasesRestore(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	user := Rect{50, 60, 220, 180}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	a.script = ffConstrainRefusedRealign(constrained)
	{
		err := s.Perform("right-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error", err)
	}
	a.frame = user // the user drags the window somewhere else entirely
	mustPerform(t, s, "left-half", "restore")
	wantFrame(t, a, user, "restore")
	s.Close()
}

// (b) A constrained failure followed by an immediate restore returns the original
// frame and clears the marker.
func TestFFConstrainedFailureThenRestoreReturnsOriginalAndClearsMarker(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	a.script = ffConstrainRefusedRealign(constrained)
	{
		err := s.Perform("right-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error", err)
	}
	mustPerform(t, s, "restore")
	wantFrame(t, a, orig, "restore")
	{
		_, valid := ffMarker(t, s)
		require.False(t, valid, "successful restore left the constrained marker set")
	}
	s.Close()
}

// (c) Two constrained failures with different actual frames, then a success, then
// restore: the original frame is returned, and the marker holds the newest Actual.
func TestFFTwoConstrainedFailuresThenSuccessRestoresOriginal(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	c1 := Rect{0, 0, 640, 800}
	c2 := Rect{0, 0, 1200, 500}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	a.script = ffConstrainRefusedRealign(c1)
	{
		err := s.Perform("right-half")
		require.Truef(t, ffIsConstrained(err, c1), "first constrained err=%v", err)
	}
	a.script = []ffApply{{kind: ffConstrain, frame: c2}}
	{
		err := s.Perform("top-half")
		require.Truef(t, ffIsConstrained(err, c2), "second constrained err=%v", err)
	}
	{
		got, valid := ffMarker(t, s)
		require.Falsef(t, !valid || got != c2, "marker=%+v valid=%v want newest %+v", got, valid, c2)
	}
	mustPerform(t, s, "left-half", "restore")
	wantFrame(t, a, orig, "restore")
	s.Close()
}

// (d) Constrained failure, then a plain rejected write (marker survives), then a
// success, then restore: the original frame is returned.
func TestFFConstrainedThenPlainFailureKeepsMarkerThenSuccessRestoresOriginal(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	a.script = ffConstrainRefusedRealign(constrained)
	{
		err := s.Perform("right-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error", err)
	}
	before := ffSnapshot(s)
	a.script = []ffApply{{kind: ffReject, err: errFFReject}}
	wantErrIs(t, s.Perform("left-half"), errFFReject)
	ffAssertStates(t, s, before)
	{
		got, valid := ffMarker(t, s)
		require.Falsef(t, !valid || got != constrained, "plain failure changed marker to %+v valid=%v", got, valid)
	}
	mustPerform(t, s, "left-half", "restore")
	wantFrame(t, a, orig, "restore")
	s.Close()
}

// (e) A constrained failure mid half-cycle in resize mode: the next same-action
// call starts the cycle from the beginning (half width) rather than continuing it.
func TestFFConstrainedFailureMidHalfCycleRestartsCycle(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 900, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentResize)
	mustPerform(t, s, "left-half", "left-half")
	wantFrame(t, a, Rect{0, 0, 800, 800}, "second left-half")
	// The third step of the cycle is constrained by the app.
	a.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	{
		err := s.Perform("left-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error", err)
	}
	// The next same-action call starts the cycle from the beginning: half width.
	mustPerform(t, s, "left-half")
	wantFrame(t, a, Rect{0, 0, 600, 800}, "after constrained failure")
	mustPerform(t, s, "restore")
	wantFrame(t, a, orig, "restore")
	s.Close()
}

// (f) A successful placement clears the marker, so a later user move to exactly the
// old constrained frame is a genuine external move and rebases restoreFrame.
func TestFFMarkerClearedBySuccessMakesOldConstrainedFrameAUserMove(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	a.script = ffConstrainRefusedRealign(constrained)
	{
		err := s.Perform("right-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error", err)
	}
	mustPerform(t, s, "right-half")
	{
		_, valid := ffMarker(t, s)
		require.False(t, valid, "successful placement left the constrained marker set")
	}
	a.frame = constrained // the user moves the window onto the old constrained frame
	mustPerform(t, s, "left-half", "restore")
	wantFrame(t, a, constrained, "restore")
	s.Close()
}

// (g) A constrained failure on a never-tracked window tracks nothing.
func TestFFConstrainedFailureOnUntrackedWindowKeepsRestoreFrameThroughMarker(t *testing.T) {
	orig := Rect{10, 10, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	w := ffWin("a", orig)
	w.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	{
		err := s.Perform("left-half")
		require.Truef(t, ffIsConstrained(err, constrained), "err=%v want constrained error", err)
	}
	// A following action must not take the constrained frame for a user move.
	mustPerform(t, s, "right-half")
	{
		got := s.states[0].restoreFrame
		require.Equalf(t, orig, got, "restoreFrame=%+v want %+v", got, orig)
	}
}
