package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHistoryIsPerWindowAndRestoreReturnsOriginal(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	b := fakeState("b", Rect{30, 30, 10, 10})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a, "b": b}, next: []string{"a", "b", "a", "b"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	mustPerform(t, s, "left", "right", "restore", "restore")
	if !sameFrame(a.frame, Rect{10, 10, 20, 20}) || !sameFrame(b.frame, Rect{30, 30, 10, 10}) {
		require.FailNowf(t, "test failure", "restore frames: a=%+v b=%+v", a.frame, b.frame)
	}
	if len(s.states) != 2 {
		require.FailNowf(t, "test failure", "states=%d", len(s.states))
	}
}

func TestShortcutActionGroupCyclesThroughSharedWindowHistory(t *testing.T) {
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}}
	t.Run("per-window, wraps, and restarts outside the group", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		b := fakeState("b", Rect{40, 30, 120, 90})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a, "b": b}, next: []string{"a", "b", "a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		for _, shortcut := range []Shortcut{group, group, group, {Key: "C", Modifiers: []string{"Command"}, Action: "center"}, group} {
			mustShortcut(t, s, shortcut)
		}
		if a.frame != (Rect{0, 0, 500, 800}) || b.frame != (Rect{0, 0, 500, 800}) {
			require.FailNowf(t, "test failure", "window frames after independent group cycles: a=%+v b=%+v", a.frame, b.frame)
		}
	})
	t.Run("switching overlapping chords and standalone actions restarts", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		backend := windowBackend(a, 6, singleDisplay)
		s := newFakeSession(backend, false)
		defer s.Close()
		otherGroup := Shortcut{Key: "B", Modifiers: []string{"Command"}, Actions: []string{"right-half", "center-half"}}
		standalone := Shortcut{Key: "C", Modifiers: []string{"Command"}, Action: "right-half"}
		steps := []struct {
			shortcut Shortcut
			want     Rect
		}{
			{group, Rect{0, 0, 500, 800}},
			{group, Rect{500, 0, 500, 800}},
			{otherGroup, Rect{500, 0, 500, 800}}, // A shared action does not carry the cycle across chords.
			{otherGroup, Rect{250, 0, 500, 800}},
			{standalone, Rect{500, 0, 500, 800}}, // Standalone right-half resets the next group press.
			{otherGroup, Rect{500, 0, 500, 800}},
		}
		for _, step := range steps {
			mustShortcut(t, s, step.shortcut)
			if a.frame != step.want {
				require.FailNowf(t, "test failure", "shortcut %+v produced %+v; want %+v", step.shortcut, a.frame, step.want)
			}
		}
	})
	t.Run("external move restarts at first action", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		backend := windowBackend(a, 3, singleDisplay)
		s := newFakeSession(backend, false)
		defer s.Close()
		mustShortcut(t, s, group, group)
		a.frame = Rect{200, 100, 300, 300}
		mustShortcut(t, s, group)
		wantFrame(t, a, Rect{0, 0, 500, 800}, "frame after external move")
	})
	t.Run("failed action retries without advancing", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		backend := windowBackend(a, 3, singleDisplay)
		s := newFakeSession(backend, false)
		defer s.Close()
		mustShortcut(t, s, group)
		a.applyErr = errors.New("fake apply failure")
		{
			err := s.PerformShortcut(group)
			require.Error(t, err, "expected fake apply failure")
		}
		mustShortcut(t, s, group)
		wantFrame(t, a, Rect{500, 0, 500, 800}, "frame after retry")
	})
}

func TestShortcutGroupRestoreAfterExternalMoveUsesSavedFrame(t *testing.T) {
	original := Rect{20, 20, 100, 100}
	s, a := modeSession(t, SubsequentNone, original, 2, singleDisplay)
	mustPerform(t, s, "left-half")
	a.frame = Rect{200, 100, 300, 300}
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"restore", "right-half"}}
	mustShortcut(t, s, group)
	wantFrame(t, a, original, "restore")
}

func TestExternalMoveInvalidatesThenRebasesRestore(t *testing.T) {
	s, a := modeSession(t, SubsequentNone, Rect{10, 10, 20, 20}, 3, nil)
	mustPerform(t, s, "left-half")
	a.frame = Rect{15, 17, 22, 24}
	mustPerform(t, s, "right-half", "restore")
	if !sameFrame(a.frame, Rect{15, 17, 22, 24}) {
		require.FailNowf(t, "test failure", "restore frame=%+v", a.frame)
	}
}

func TestExplicitRestoreAfterExternalMoveUsesSavedUserFrame(t *testing.T) {
	original := Rect{10, 10, 20, 20}
	s, a := modeSession(t, SubsequentNone, original, 2, nil)
	mustPerform(t, s, "left-half")
	a.frame = Rect{35, 25, 45, 35}
	mustPerform(t, s, "restore")
	if !sameFrame(a.frame, original) {
		require.FailNowf(t, "test failure", "frame=%+v want %+v", a.frame, original)
	}
}

func TestFailedApplyAfterExternalMoveDoesNotCommitHistory(t *testing.T) {
	original := Rect{10, 10, 20, 20}
	s, a := modeSession(t, SubsequentNone, original, 3, nil)
	mustPerform(t, s, "left-half")
	a.frame = Rect{35, 25, 45, 35}
	mustFail(t, s, a, "right-half")
	mustPerform(t, s, "restore")
	if !sameFrame(a.frame, original) {
		require.FailNowf(t, "test failure", "failed action changed restore history to %+v", a.frame)
	}
}

func TestFailedApplyDoesNotCreateHistory(t *testing.T) {
	a := fakeState("a", Rect{1, 2, 30, 40})
	a.applyErr = errors.New("apply rejected")
	backend := windowBackend(a, 2, nil)
	s := newFakeSession(backend, false)
	defer s.Close()
	{
		err := s.Perform("left-half")
		require.Error(t, err, "expected apply error")
	}
	if len(s.states) != 0 {
		require.FailNowf(t, "test failure", "failed apply stored %d states", len(s.states))
	}
	{
		err := s.Perform("restore")
		require.Error(t, err, "restore should have no successful history")
	}
}

func TestRepeatedMaximizeRestoresOnlyWhenEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("enabled=%v", enabled), func(t *testing.T) {
			a := fakeState("a", Rect{10, 10, 20, 20})
			backend := windowBackend(a, 2, nil)
			s := newFakeSession(backend, enabled)
			defer s.Close()
			mustPerform(t, s, "max", "maximize")
			want := Rect{0, 0, 100, 100}
			if enabled {
				want = Rect{10, 10, 20, 20}
			}
			if !sameFrame(a.frame, want) {
				require.FailNowf(t, "test failure", "frame=%+v want=%+v", a.frame, want)
			}
		})
	}
}

func TestRepeatedMaximizeResetsAfterOtherActionAndOnToggle(t *testing.T) {
	start := Rect{10, 10, 20, 20}
	a := fakeState("a", start)
	backend := windowBackend(a, 6, nil)
	s := newFakeSession(backend, true)
	defer s.Close()
	mustPerform(t, s, "maximize", "maximize", "maximize", "maximize", "almost-maximize", "almost-maximize")
	// The last almost-maximize pair restores the frame captured before it.
	if !sameFrame(a.frame, Rect{10, 10, 20, 20}) {
		require.FailNowf(t, "test failure", "final maximize pair frame=%+v", a.frame)
	}
	b := fakeState("b", start)
	backend2 := windowBackend(b, 3, nil)
	s2 := newFakeSession(backend2, true)
	defer s2.Close()
	mustPerform(t, s2, "maximize", "left-half", "maximize")
	require.False(t, sameFrame(b.frame, start), "maximize incorrectly toggled through intervening action")
}

func TestHistoryCloseAndEvictionReleaseRetainedWindows(t *testing.T) {
	states := map[string]*fakeWindowState{}
	ids := make([]string, maxTrackedWindows+1)
	for i := range ids {
		ids[i] = fmt.Sprint(i)
		states[ids[i]] = fakeState(ids[i], Rect{1, 1, 10, 10})
	}
	backend := &fakeHistoryBackend{states: states, next: append([]string(nil), ids...)}
	s := newFakeSession(backend, false)
	for range ids {
		mustPerform(t, s, "left-half")
	}
	if len(s.states) != maxTrackedWindows || states[ids[0]].closed != 1 {
		require.FailNowf(t, "test failure", "retained=%d first-close=%d", len(s.states), states[ids[0]].closed)
	}
	s.Close()
	if len(s.states) != 0 || states[ids[1]].closed != 1 {
		require.FailNowf(t, "test failure", "cleanup retained=%d second-close=%d", len(s.states), states[ids[1]].closed)
	}
}
