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
			p := &placementPlan{
				context: placementContext{frame: frame, shortcutGroup: tc.group},
				history: placementHistory{index: tc.idx,
					state: &historyState{lastFrame: tc.last, lastShortcutGroup: "cmd+x", lastShortcutAction: "center"}},
			}
			noErr(t, p.resolveShortcutGroup(group))
			require.True(t, p.context.known)
			require.Equal(t, tc.want, p.context.action)
			require.Equal(t, tc.want, p.context.groupAction)
		})
	}
}

func TestResolveShortcutGroupInvalidEntryDoesNotCloseWindow(t *testing.T) {
	state := &fakeWindowState{id: "w"}
	w := &fakeWindow{state: state}
	p := &placementPlan{history: placementHistory{index: -1, state: &historyState{window: w}}}
	{
		err := p.resolveShortcutGroup([]string{"not-an-action"})
		require.Error(t, err, "want an invalid action error")
	}
	require.Zero(t, state.closed, "planning must leave window cleanup to performWindow")
}

func TestForgetUserMoveKeepsConstrainedFrame(t *testing.T) {
	moved := Rect{X: 10, Y: 10, Width: 300, Height: 200}
	for _, constrained := range []bool{false, true} {
		p := &placementPlan{
			context: placementContext{frame: moved},
			history: placementHistory{index: 0, baseCycleIndex: 2, state: &historyState{
				restoreFrame: Rect{Width: 100, Height: 100}, lastFrame: Rect{Width: 50, Height: 50},
				lastAction: "left-half", preMaxValid: true, halfCycleIndex: 1, lastSubPosition: "x",
				constrainedFrame: moved, constrainedValid: constrained,
			}},
		}
		p.forgetUserMove()
		wantRestore := moved
		if constrained {
			wantRestore = Rect{Width: 100, Height: 100}
		}
		if p.history.state.restoreFrame != wantRestore {
			require.FailNowf(t, "test failure", "constrained=%v restore=%v, want %v", constrained, p.history.state.restoreFrame, wantRestore)
		}
		state := p.history.state
		if state.lastAction != "" || state.preMaxValid || state.halfCycleIndex != 2 || state.lastSubPosition != "" {
			require.FailNowf(t, "test failure", "constrained=%v repeat state kept: %+v", constrained, *state)
		}
	}
}

func TestForgetUserMoveLeavesUnmovedWindow(t *testing.T) {
	frame := Rect{Width: 50, Height: 50}
	p := &placementPlan{
		context: placementContext{frame: frame},
		history: placementHistory{index: 0, state: &historyState{lastFrame: frame, lastAction: "left-half", halfCycleIndex: 1}},
	}
	p.forgetUserMove()
	if p.history.state.lastAction != "left-half" || p.history.state.halfCycleIndex != 1 {
		require.FailNowf(t, "test failure", "unmoved window lost its repeat state: %+v", *p.history.state)
	}
}

func TestRecordPlacementHistoryStayedPutKeepsLastAction(t *testing.T) {
	s := newActionSession(DefaultSettings())
	p := &placementPlan{
		context: placementContext{action: "next-display", shortcutGroup: "cmd+x", groupAction: "next-display"},
		target:  placementTarget{action: "next-display", stayedPut: true, frame: Rect{X: 5, Width: 10, Height: 10}},
		history: placementHistory{
			state:     &historyState{lastAction: "left-half"},
			unchanged: historyState{lastAction: "left-half", actionCount: 3}},
	}
	settlement := &placementSettlement{}
	s.recordPlacementHistory(p, settlement)
	state := p.history.state
	if state.lastAction != "left-half" || state.actionCount != 3 {
		require.FailNowf(t, "test failure", "stayed-put action replaced the history: %+v", *state)
	}
	if state.lastFrame != p.target.frame || state.lastShortcutGroup != "cmd+x" || state.lastShortcutAction != "next-display" {
		require.FailNowf(t, "test failure", "stayed-put action did not advance the shortcut cycle: %+v", *state)
	}
	require.True(t, settlement.historyRecorded, "historyRecorded not set")
}
