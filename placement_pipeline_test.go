package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveShortcutGroupAdvancesFromLastEntry(t *testing.T) {
	frame := Rect{X: 0, Y: 0, Width: 500, Height: 400}
	group := []string{"left-half", "center", "right-half"}
	tests := []struct {
		name  string
		idx   int
		last  Rect
		group string
		want  string
	}{
		{"untracked window starts the group", -1, frame, "cmd+x", "left-half"},
		{"next entry after the last one", 0, frame, "cmd+x", "right-half"},
		{"moved window starts again", 0, Rect{X: 200, Width: 500, Height: 400}, "cmd+x", "left-half"},
		{"another shortcut starts again", 0, frame, "cmd+y", "left-half"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &placementPlan{idx: tc.idx, frame: frame, shortcutGroup: tc.group,
				state: &historyState{lastFrame: tc.last, lastShortcutGroup: "cmd+x", lastShortcutAction: "center"}}
			noErr(t, p.resolveShortcutGroup(group))
			if p.action != tc.want || p.groupAction != tc.want || !p.ok {
				require.FailNowf(t, "test failure", "action=%q group=%q ok=%v, want %q", p.action, p.groupAction, p.ok, tc.want)
			}
		})
	}
}

func TestResolveShortcutGroupInvalidEntryClosesUntrackedWindow(t *testing.T) {
	state := &fakeWindowState{id: "w"}
	w := &fakeWindow{state: state}
	p := &placementPlan{idx: -1, state: &historyState{window: w}}
	{
		err := p.resolveShortcutGroup([]string{"not-an-action"})
		require.Error(t, err, "want an invalid action error")
	}
	if state.closed != 1 {
		require.FailNowf(t, "test failure", "closed=%d, want 1", state.closed)
	}
}

func TestForgetUserMoveKeepsConstrainedFrame(t *testing.T) {
	moved := Rect{X: 10, Y: 10, Width: 300, Height: 200}
	for _, constrained := range []bool{false, true} {
		p := &placementPlan{idx: 0, frame: moved, baseCycleIndex: 2, state: &historyState{
			restoreFrame: Rect{Width: 100, Height: 100}, lastFrame: Rect{Width: 50, Height: 50},
			lastAction: "left-half", preMaxValid: true, halfCycleIndex: 1, lastSubPosition: "x",
			constrainedFrame: moved, constrainedValid: constrained,
		}}
		p.forgetUserMove()
		wantRestore := moved
		if constrained {
			wantRestore = Rect{Width: 100, Height: 100}
		}
		if p.state.restoreFrame != wantRestore {
			require.FailNowf(t, "test failure", "constrained=%v restore=%v, want %v", constrained, p.state.restoreFrame, wantRestore)
		}
		if p.state.lastAction != "" || p.state.preMaxValid || p.state.halfCycleIndex != 2 || p.state.lastSubPosition != "" {
			require.FailNowf(t, "test failure", "constrained=%v repeat state kept: %+v", constrained, *p.state)
		}
	}
}

func TestForgetUserMoveLeavesUnmovedWindow(t *testing.T) {
	frame := Rect{Width: 50, Height: 50}
	p := &placementPlan{idx: 0, frame: frame, state: &historyState{lastFrame: frame, lastAction: "left-half", halfCycleIndex: 1}}
	p.forgetUserMove()
	if p.state.lastAction != "left-half" || p.state.halfCycleIndex != 1 {
		require.FailNowf(t, "test failure", "unmoved window lost its repeat state: %+v", *p.state)
	}
}

func TestRecordPlacementHistoryStayedPutKeepsLastAction(t *testing.T) {
	s := newActionSession(DefaultSettings())
	p := &placementPlan{action: "next-display", resultingAction: "next-display", stayedPut: true,
		shortcutGroup: "cmd+x", groupAction: "next-display", target: Rect{X: 5, Width: 10, Height: 10},
		state:     &historyState{lastAction: "left-half"},
		unchanged: historyState{lastAction: "left-half", actionCount: 3}}
	s.recordPlacementHistory(p)
	if p.state.lastAction != "left-half" || p.state.actionCount != 3 {
		require.FailNowf(t, "test failure", "stayed-put action replaced the history: %+v", *p.state)
	}
	if p.state.lastFrame != p.target || p.state.lastShortcutGroup != "cmd+x" || p.state.lastShortcutAction != "next-display" {
		require.FailNowf(t, "test failure", "stayed-put action did not advance the shortcut cycle: %+v", *p.state)
	}
	require.True(t, p.historyRecorded, "historyRecorded not set")
}
