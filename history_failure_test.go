package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFFFailedFirstPlacementTracksNothingAndClosesHandleOnce(t *testing.T) {
	w := ffWin("a", Rect{10, 10, 300, 200})
	w.script = []ffApply{{kind: ffReject, err: errFFReject}}
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	wantErrIs(t, s.Perform("left-half"), errFFReject)
	if len(s.states) != 0 {
		require.FailNowf(t, "test failure", "failed first placement tracked %d windows", len(s.states))
	}
	wantFrame(t, w, Rect{10, 10, 300, 200}, "rejected write moved window to")
	ffAssertCloses(t, b, []int{1})
	ffRestoreUnavailable(t, s.Perform("restore"))
	ffAssertCloses(t, b, []int{1, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1})
}

func TestFFInvalidActionGroupClosesNewHandleWithoutTracking(t *testing.T) {
	w := ffWin("a", Rect{10, 10, 300, 200})
	b := newFFBackend(w)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	h, err := b.open()
	require.NoError(t, err)
	err = s.performWindow(h, "left-half", []string{"not-an-action"}, "cmd+x", coop.SourceKeyboardShortcut)
	require.Error(t, err)
	require.Empty(t, s.states)
	ffAssertCloses(t, b, []int{1})
}

func TestFFInvalidActionGroupClosesEquivalentIncomingHandle(t *testing.T) {
	w := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)
	h, err := b.open()
	require.NoError(t, err)
	err = s.performWindow(h, "left-half", []string{"not-an-action"}, "cmd+x", coop.SourceKeyboardShortcut)
	require.Error(t, err)
	ffAssertStates(t, s, before)
	ffAssertCloses(t, b, []int{0, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1})
}

func TestFFFailedTrackedPlacementLeavesStateIdenticalAndRestoreOriginal(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	w := ffWin("a", orig)
	b := newFFBackend(w)
	b.queue("a", "a", "a")
	s := ffSession(b, false, SubsequentResize)
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)
	w.script = []ffApply{{kind: ffReject, err: errFFReject}}
	wantErrIs(t, s.Perform("left-half"), errFFReject)
	ffAssertStates(t, s, before)
	// Handle counts: the retained handle is untouched, the per-call handle closed once.
	ffAssertCloses(t, b, []int{0, 1})
	mustPerform(t, s, "restore")
	wantFrame(t, w, orig, "restore")
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1})
}

func TestFFFailedHalfResizeCycleIsInvisibleToLaterCalls(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	steps := []ffStep{{"left-half", false}, {"left-half", false}, {"left-half", true}, {"left-half", false}, {"left-half", false}}
	got := ffRunScenario(t, SubsequentResize, false, orig, steps)
	want := ffRunScenario(t, SubsequentResize, false, orig, ffWithoutFailures(steps))
	ffCompareFrames(t, got, want)
	// Pin the cycle itself: 1/2, 2/3, 1/3, 1/2 of the 1200pt display, then the original frame.
	ffCompareFrames(t, got, []Rect{{0, 0, 600, 800}, {0, 0, 800, 800}, {0, 0, 400, 800}, {0, 0, 600, 800}, orig})
}

func TestFFFailedThirdAndFourthCyclesAreInvisibleToLaterCalls(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	thirds := []ffStep{{"first-third", false}, {"first-third", false}, {"first-third", true}, {"first-third", false}, {"first-third", false}}
	got := ffRunScenario(t, SubsequentResize, false, orig, thirds)
	ffCompareFrames(t, got, ffRunScenario(t, SubsequentResize, false, orig, ffWithoutFailures(thirds)))
	ffCompareFrames(t, got, []Rect{{0, 0, 400, 800}, {400, 0, 400, 800}, {800, 0, 400, 800}, {0, 0, 400, 800}, orig})

	fourths := []ffStep{{"first-fourth", false}, {"first-fourth", true}, {"first-fourth", false}, {"first-fourth", false}, {"first-fourth", false}}
	ffCompareFrames(t,
		ffRunScenario(t, SubsequentResize, false, orig, fourths),
		ffRunScenario(t, SubsequentResize, false, orig, ffWithoutFailures(fourths)))
}

func TestFFFailedRepeatedMaximizeIsInvisibleAndRestoresPrevious(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	full := Rect{0, 0, 1200, 800}
	// The second call fails while it would have been the repeat-restore; the third
	// must still restore the pre-maximize frame, exactly as if the failure never happened.
	steps := []ffStep{{"maximize", false}, {"maximize", true}, {"maximize", false}, {"maximize", false}}
	got := ffRunScenario(t, SubsequentNone, true, orig, steps)
	ffCompareFrames(t, got, ffRunScenario(t, SubsequentNone, true, orig, ffWithoutFailures(steps)))
	ffCompareFrames(t, got, []Rect{full, orig, full, orig})
}

func TestFFTrackedWindowHandlesCloseOncePerCallAndRetainedOnlyUntilClose(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	w := ffWin("a", orig)
	b := newFFBackend(w)
	b.queue("a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	ffAssertCloses(t, b, []int{0})
	w.script = []ffApply{{kind: ffReject, err: errFFReject}}
	{
		err := s.Perform("right-half")
		require.Error(t, err, "expected rejection")
	}
	ffAssertCloses(t, b, []int{0, 1})
	mustPerform(t, s, "right-half")
	ffAssertCloses(t, b, []int{0, 1, 1})
	mustPerform(t, s, "restore")
	ffAssertCloses(t, b, []int{0, 1, 1, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
}

func TestFFDisplayFailuresTrackNothingAndCloseHandles(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		empty bool
		want  error
	}{
		{"error", errFFDisplays, false, errFFDisplays},
		{"zero displays", nil, true, errNoDisplays},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/new window", func(t *testing.T) {
			w := ffWin("a", Rect{10, 10, 300, 200})
			b := newFFBackend(w)
			b.queue("a")
			b.displayErr = tc.err
			b.empty = tc.empty
			s := ffSession(b, false, SubsequentNone)
			wantErrIs(t, s.Perform("left-half"), tc.want)
			if len(s.states) != 0 {
				require.FailNowf(t, "test failure", "tracked %d windows", len(s.states))
			}
			ffAssertCloses(t, b, []int{1})
			wantFrame(t, w, Rect{10, 10, 300, 200}, "window moved to")
		})
		t.Run(tc.name+"/tracked window", func(t *testing.T) {
			w := ffWin("a", Rect{10, 10, 300, 200})
			b := newFFBackend(w)
			b.queue("a", "a")
			s := ffSession(b, false, SubsequentNone)
			mustPerform(t, s, "left-half")
			before := ffSnapshot(s)
			frame := w.frame
			b.displayErr = tc.err
			b.empty = tc.empty
			wantErrIs(t, s.Perform("right-half"), tc.want)
			ffAssertStates(t, s, before)
			wantFrame(t, w, frame, "window moved to")
			ffAssertCloses(t, b, []int{0, 1})
		})
	}
}

func TestFFOpenFailureTracksNothingAndClosesNothing(t *testing.T) {
	w := ffWin("a", Rect{10, 10, 300, 200})
	b := newFFBackend(w)
	b.openErr = errFFOpen
	s := ffSession(b, false, SubsequentNone)
	wantErrIs(t, s.Perform("left-half"), errFFOpen)
	if len(s.states) != 0 || len(b.handles) != 0 || b.displayCalls != 0 {
		require.FailNowf(t, "test failure", "states=%d handles=%d displayCalls=%d", len(s.states), len(b.handles), b.displayCalls)
	}

	// A tracked window whose open fails keeps its history and closes nothing.
	b.openErr = nil
	b.queue("a")
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)
	b.openErr = errFFOpen
	wantErrIs(t, s.Perform("restore"), errFFOpen)
	ffAssertStates(t, s, before)
	ffAssertCloses(t, b, []int{0})
}

func TestFFDisappearedWindowKeepsStateAndNewWindowGetsFreshHistory(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	placed := Rect{0, 0, 600, 800}
	other := Rect{30, 30, 400, 300}
	a := ffWin("a", orig)
	bw := ffWin("b", other)
	b := newFFBackend(a, bw)
	b.queue("a", "a", "b", "b")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)

	// The window disappears: its element is stale, so the next write fails.
	a.gone = errFFStale
	wantErrIs(t, s.Perform("right-half"), errFFStale)
	ffAssertStates(t, s, before)
	ffAssertCloses(t, b, []int{0, 1})

	// A different window gets its own history, based on its own frame.
	mustPerform(t, s, "right-half")
	if len(s.states) != 2 {
		require.FailNowf(t, "test failure", "states=%d want 2 (dead window stays retained until eviction or Close)", len(s.states))
	}
	if s.states[1].restoreFrame != other {
		require.FailNowf(t, "test failure", "new window restoreFrame=%+v want its own %+v", s.states[1].restoreFrame, other)
	}
	mustPerform(t, s, "restore")
	wantFrame(t, bw, other, "restore on new window")
	wantFrame(t, a, placed, "dead window frame changed to")
	// The dead window's retained handle is only released by session Close.
	ffAssertCloses(t, b, []int{0, 1, 0, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
}

func TestFFSameIdentityHandlesShareHistory(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half", "restore")
	require.True(t, (b.handles[0]) != (b.handles[1]), "test precondition: handles must be distinct objects")
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "same identity tracked %d states", len(s.states))
	}
	wantFrame(t, a, orig, "second handle restored")
	s.Close()
}

func TestFFDistinctIdentityWithIdenticalFramesDoesNotShareHistory(t *testing.T) {
	frame := Rect{0, 0, 800, 600}
	a := ffWin("a", frame)
	bw := ffWin("b", frame)
	b := newFFBackend(a, bw)
	b.queue("a", "b", "b", "b", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	// b has the same frame as a but is a different window: it must not see a's history.
	ffRestoreUnavailable(t, s.Perform("restore"))
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "states=%d want 1", len(s.states))
	}
	mustPerform(t, s, "right-half")
	if len(s.states) != 2 {
		require.FailNowf(t, "test failure", "states=%d want 2", len(s.states))
	}
	mustPerform(t, s, "restore")
	wantFrame(t, bw, frame, "b restored")
	mustPerform(t, s, "restore")
	wantFrame(t, a, frame, "a restored")
	s.Close()
}

func TestFFBoundedRetentionEvictsFirstInsertedWindowAndEvictedIsFresh(t *testing.T) {
	n := maxTrackedWindows
	orig := Rect{5, 5, 50, 50}
	var windows []*ffWindowState
	var order []string
	for i := 0; i <= n; i++ {
		id := fmt.Sprint(i)
		windows = append(windows, ffWin(id, orig))
		if i < n {
			order = append(order, id)
		}
	}
	// Re-place window 0 after the table is full (a touch, not an insert), then add window n.
	order = append(order, "0", fmt.Sprint(n))
	b := newFFBackend(windows...)
	b.queue(order...)
	s := ffSession(b, false, SubsequentNone)
	defer s.Close()
	for i := 0; i < n; i++ {
		mustPerform(t, s, "left-half")
		if len(s.states) > n {
			require.FailNowf(t, "test failure", "tracked %d windows, bound is %d", len(s.states), n)
		}
	}
	mustPerform(t, s, "left-half")
	if len(s.states) != n {
		require.FailNowf(t, "test failure", "touch changed tracked count to %d", len(s.states))
	}
	// Eviction is by first insertion (FIFO): window 0 is evicted even though it was the most recently placed.
	mustPerform(t, s, "left-half")
	if len(s.states) != n {
		require.FailNowf(t, "test failure", "tracked %d windows after eviction, want %d", len(s.states), n)
	}
	{
		got := s.states[0].window.(*ffHandle).state.id
		require.Equalf(t, string("1"), got, "oldest retained window=%s want 1 (window 0 should be evicted)", got)
	}
	want := make([]int, len(b.handles))
	want[0] = 1 // evicted retained handle for window 0
	want[n] = 1 // per-call handle of the touch on window 0
	ffAssertCloses(t, b, want)

	// The evicted window has no history any more.
	b.queue("0", "0", "0")
	ffRestoreUnavailable(t, s.Perform("restore"))
	mustPerform(t, s, "left-half")
	// Its new history starts from the frame it has now, not from the evicted original.
	evictedFrame := windows[0].frame
	mustPerform(t, s, "restore")
	require.NotEqualf(t, orig, evictedFrame, "test precondition: window 0 should have moved away from %+v", orig)
	if windows[0].frame != evictedFrame {
		require.FailNowf(t, "test failure", "restore frame=%+v want the post-eviction baseline %+v (evicted original %+v was reused)", windows[0].frame, evictedFrame, orig)
	}
}

func TestFFSessionCloseReleasesRetainedHandlesOnceAndPerformAfterCloseIsFresh(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	a := ffWin("a", orig)
	b1 := ffWin("b", orig)
	c := ffWin("c", orig)
	b := newFFBackend(a, b1, c)
	b.queue("a", "b", "c", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half", "left-half", "left-half")
	ffAssertCloses(t, b, []int{0, 0, 0})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1})
	if len(s.states) != 0 {
		require.FailNowf(t, "test failure", "states after Close=%d", len(s.states))
	}
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1})

	// After Close the session behaves like a new one: the window has no history.
	ffRestoreUnavailable(t, s.Perform("restore"))
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
	reopened := a.frame // the window's frame at reopen is the baseline for the fresh history
	mustPerform(t, s, "right-half")
	if len(s.states) != 1 || s.states[0].restoreFrame != reopened || reopened == orig {
		require.FailNowf(t, "test failure", "fresh session states=%d restoreFrame=%+v want reopen frame %+v (not original %+v)", len(s.states), s.states[0].restoreFrame, reopened, orig)
	}
	ffAssertCloses(t, b, []int{1, 1, 1, 1, 0})
	s.Close()
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1, 1})
}

func TestFFRestoreFailureLeavesStateAndRetrySucceeds(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	placed := Rect{0, 0, 600, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)
	a.script = []ffApply{{kind: ffReject, err: errFFRestore}}
	wantErrIs(t, s.Perform("restore"), errFFRestore)
	ffAssertStates(t, s, before)
	wantFrame(t, a, placed, "rejected restore moved window to")
	ffAssertCloses(t, b, []int{0, 1})
	mustPerform(t, s, "restore")
	wantFrame(t, a, orig, "retried restore")
	ffAssertCloses(t, b, []int{0, 1, 1})
	s.Close()
}

func TestFFRestoreWithoutHistoryClosesItsHandleOnce(t *testing.T) {
	a := ffWin("a", Rect{1, 2, 30, 40})
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	ffRestoreUnavailable(t, s.Perform("restore"))
	if len(s.states) != 0 {
		require.FailNowf(t, "test failure", "restore without history tracked %d windows", len(s.states))
	}
	ffAssertCloses(t, b, []int{1})
	if b.displayCalls != 0 {
		require.FailNowf(t, "test failure", "restore queried displays %d times", b.displayCalls)
	}
}

func TestFFUnknownActionNeverOpensWindow(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	err := s.Perform("not-a-real-action")
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "invalid action"), "err=%v want invalid action", err)
	if b.opens != 0 || len(b.handles) != 0 || b.displayCalls != 0 || len(s.states) != 0 {
		require.FailNowf(t, "test failure", "opens=%d handles=%d displayCalls=%d states=%d", b.opens, len(b.handles), b.displayCalls, len(s.states))
	}

	// On a tracked session it also changes nothing.
	b.queue("a")
	mustPerform(t, s, "left-half")
	before := ffSnapshot(s)
	opens := b.opens
	{
		err := s.Perform("bogus")
		require.Error(t, err, "expected invalid action")
	}
	if b.opens != opens {
		require.FailNowf(t, "test failure", "invalid action opened a window (opens %d -> %d)", opens, b.opens)
	}
	ffAssertStates(t, s, before)
	s.Close()
}
