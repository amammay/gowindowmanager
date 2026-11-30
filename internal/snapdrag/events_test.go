package snapdrag

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSnapCoalesceKeepsLastDraggedOfEachRun(t *testing.T) {
	events := []Event{
		{Kind: KindDragged, Timestamp: 1},
		{Kind: KindDragged, Timestamp: 2},
		{Kind: KindDragged, Timestamp: 3, Modifiers: 0x100000},
		{Kind: KindUp, Timestamp: 4},
		{Kind: KindDragged, Timestamp: 5},
		{Kind: KindKeyDown, Timestamp: 6},
		{Kind: KindDragged, Timestamp: 7},
		{Kind: KindDragged, Timestamp: 8},
	}
	got := CoalesceEvents(events)
	want := []struct {
		kind EventKind
		ts   float64
	}{{KindDragged, 3}, {KindUp, 4}, {KindDragged, 5}, {KindKeyDown, 6}, {KindDragged, 8}}
	require.Lenf(t, got, len(want), "coalesced to %d events, want %d: %+v", len(got), len(want), got)
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Timestamp != w.ts {
			require.FailNowf(t, "test failure", "event %d = kind %d at %g, want kind %d at %g", i, got[i].Kind, got[i].Timestamp, w.kind, w.ts)
		}
	}
	if got[0].Modifiers != 0x100000 {
		require.FailNowf(t, "test failure", "the last event of a run must keep its modifiers, got %#x", got[0].Modifiers)
	}
	require.Len(t, CoalesceEvents(nil), 0, "no events must coalesce to none")
}
