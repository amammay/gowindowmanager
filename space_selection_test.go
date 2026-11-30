package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Helpers mirror upstream's test candidates: a window with an ID, a window with
// only a PID and frame, and the focused flag.
func spaceIDCand(id uint32, pid int, frame Rect) spaceCandidate {
	return spaceCandidate{frame: frame, windowID: id, hasID: true, pid: pid, hasPID: true}
}

func spacePIDCand(pid int, frame Rect) spaceCandidate {
	return spaceCandidate{frame: frame, pid: pid, hasPID: true}
}

func spaceFocused(c spaceCandidate) spaceCandidate {
	c.focused = true
	return c
}

func spaceRec(id uint32, pid int, frame Rect) spaceWindowRecord {
	return spaceWindowRecord{id: id, pid: pid, frame: frame}
}

func TestSelectCurrentSpaceWindows(t *testing.T) {
	shared := Rect{10, 20, 200, 200}
	covered := Rect{300, 20, 200, 200}
	cases := []struct {
		name       string
		candidates []spaceCandidate
		visible    []spaceWindowRecord
		tolerance  float64
		want       []int
	}{
		{
			name:       "identified window kept when its ID is on screen",
			candidates: []spaceCandidate{spaceIDCand(101, 42, shared)},
			visible:    []spaceWindowRecord{spaceRec(101, 42, shared)},
			tolerance:  spaceFrameTolerance,
			want:       []int{0},
		},
		{
			name:       "identified window dropped when its ID is not on screen",
			candidates: []spaceCandidate{spaceIDCand(101, 42, shared)},
			visible:    []spaceWindowRecord{spaceRec(102, 42, shared)},
			want:       []int{},
		},
		{
			name:       "identified window kept by ID alone even when pid and frame differ",
			candidates: []spaceCandidate{spaceIDCand(101, 42, shared)},
			visible:    []spaceWindowRecord{spaceRec(101, 99, covered)},
			tolerance:  spaceFrameTolerance,
			want:       []int{0},
		},
		{
			name:       "focused identified window kept when absent from the list",
			candidates: []spaceCandidate{spaceFocused(spaceIDCand(101, 42, shared))},
			visible:    nil,
			want:       []int{0},
		},
		{
			name:       "focused ID-less window kept when absent from the list",
			candidates: []spaceCandidate{spaceFocused(spacePIDCand(42, shared))},
			visible:    nil,
			want:       []int{0},
		},
		{
			name:       "ID-less window matched by pid and frame",
			candidates: []spaceCandidate{spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 42, shared)},
			want:       []int{0},
		},
		{
			name:       "ID-less window with no matching record dropped",
			candidates: []spaceCandidate{spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 42, covered)},
			want:       []int{},
		},
		{
			name:       "ID-less window with another pid dropped",
			candidates: []spaceCandidate{spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 43, shared)},
			want:       []int{},
		},
		{
			name:       "ID-less window without a pid dropped",
			candidates: []spaceCandidate{{frame: shared}},
			visible:    []spaceWindowRecord{spaceRec(201, 42, shared)},
			want:       []int{},
		},
		{
			name:       "two identical ID-less windows with one record are both dropped",
			candidates: []spaceCandidate{spacePIDCand(42, shared), spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 42, shared)},
			want:       []int{},
		},
		{
			name:       "two identical ID-less windows with two records are both kept",
			candidates: []spaceCandidate{spacePIDCand(42, shared), spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 42, shared), spaceRec(202, 42, shared)},
			want:       []int{0, 1},
		},
		{
			name: "focused ID-less twin still competes for the one record",
			candidates: []spaceCandidate{
				spaceFocused(spacePIDCand(42, shared)),
				spacePIDCand(42, shared),
			},
			visible: []spaceWindowRecord{spaceRec(201, 42, shared)},
			want:    []int{0},
		},
		{
			name: "CG record claimed by an identified window cannot match an ID-less one",
			candidates: []spaceCandidate{
				spaceIDCand(101, 42, shared),
				spacePIDCand(42, shared),
			},
			visible: []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(102, 42, shared)},
			want:    []int{0, 1},
		},
		{
			name: "claimed record leaves the ID-less window unmatched",
			candidates: []spaceCandidate{
				spacePIDCand(42, shared),
				spaceIDCand(101, 42, shared),
			},
			visible: []spaceWindowRecord{spaceRec(101, 42, shared)},
			want:    []int{1},
		},
		{
			name:       "frame within tolerance matches",
			candidates: []spaceCandidate{spacePIDCand(42, Rect{300.5, 20, 200.5, 200})},
			visible:    []spaceWindowRecord{spaceRec(201, 42, Rect{301, 20, 201, 200})},
			tolerance:  0.5,
			want:       []int{0},
		},
		{
			name:       "frame just outside tolerance does not match",
			candidates: []spaceCandidate{spacePIDCand(42, Rect{300, 20, 200, 200})},
			visible:    []spaceWindowRecord{spaceRec(201, 42, Rect{301.25, 20, 200, 200})},
			tolerance:  spaceFrameTolerance,
			want:       []int{},
		},
		{
			name:       "frame exactly at tolerance matches",
			candidates: []spaceCandidate{spacePIDCand(42, Rect{300, 20, 200, 200})},
			visible:    []spaceWindowRecord{spaceRec(201, 42, Rect{301, 20, 200, 200})},
			tolerance:  spaceFrameTolerance,
			want:       []int{0},
		},
		{
			name:       "rounding tolerance applies to each frame component",
			candidates: []spaceCandidate{spacePIDCand(42, Rect{-300, -20, 200, 100})},
			visible: []spaceWindowRecord{
				spaceRec(201, 42, Rect{-299.5, -19.5, 200.5, 100.5}),
				spaceRec(202, 42, Rect{-300.5, -20.5, 199.5, 99.5}),
			},
			tolerance: 0.5,
			want:      []int{0},
		},
		{
			name:       "a component beyond tolerance rejects the frame even if far edges agree",
			candidates: []spaceCandidate{spacePIDCand(42, Rect{-300, -20, 200, 100})},
			visible:    []spaceWindowRecord{spaceRec(201, 42, Rect{-300.5, -20, 200.75, 100})},
			tolerance:  0.5,
			want:       []int{},
		},
		{
			name:       "negative tolerance is treated as zero and still matches exact frames",
			candidates: []spaceCandidate{spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 42, shared)},
			tolerance:  -1,
			want:       []int{0},
		},
		{
			name:       "negative tolerance is treated as zero and rejects near frames",
			candidates: []spaceCandidate{spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(201, 42, Rect{10.5, 20, 200, 200})},
			tolerance:  -1,
			want:       []int{},
		},
		{
			name:       "duplicate CG IDs count once as evidence",
			candidates: []spaceCandidate{spaceFocused(spacePIDCand(42, shared)), spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(101, 42, shared)},
			tolerance:  0.5,
			want:       []int{0},
		},
		{
			name:       "identical identified twins on screen both kept",
			candidates: []spaceCandidate{spaceFocused(spacePIDCand(42, shared)), spacePIDCand(42, shared)},
			visible:    []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(102, 42, shared)},
			want:       []int{0, 1},
		},
		{
			name: "covered window kept beside an identical twin",
			candidates: []spaceCandidate{
				spaceFocused(spacePIDCand(42, shared)),
				spacePIDCand(42, covered),
			},
			visible: []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(103, 42, covered)},
			want:    []int{0, 1},
		},
		{
			name: "ID-less window ignores another application's records",
			candidates: []spaceCandidate{
				spaceFocused(spaceIDCand(101, 42, shared)),
				spacePIDCand(42, covered),
			},
			visible: []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(201, 43, covered)},
			want:    []int{0},
		},
		{
			name: "forced matches kept and ambiguous ones excluded",
			candidates: []spaceCandidate{
				spaceFocused(spacePIDCand(42, shared)),
				spacePIDCand(42, shared),
				spacePIDCand(42, Rect{10.5, 20, 200, 200}),
			},
			visible: []spaceWindowRecord{
				spaceRec(101, 42, shared),
				spaceRec(102, 42, Rect{10.9, 20, 200, 200}),
				spaceRec(103, 42, Rect{11, 20, 200, 200}),
			},
			tolerance: 0.5,
			want:      []int{0, 2},
		},
		{
			name: "distinct matches across overlapping tolerance all kept",
			candidates: []spaceCandidate{
				spaceFocused(spacePIDCand(42, Rect{0, 20, 100, 100})),
				spacePIDCand(42, Rect{0.5, 20, 100, 100}),
				spacePIDCand(42, Rect{1, 20, 100, 100}),
			},
			visible: []spaceWindowRecord{
				spaceRec(101, 42, Rect{0, 20, 100, 100}),
				spaceRec(102, 42, Rect{0.5, 20, 100, 100}),
				spaceRec(103, 42, Rect{1, 20, 100, 100}),
			},
			tolerance: 0.5,
			want:      []int{0, 1, 2},
		},
		{
			name: "partial matches resolve to a full matching",
			candidates: []spaceCandidate{
				spacePIDCand(42, Rect{0.5, 20, 100, 100}),
				spacePIDCand(42, Rect{0, 20, 100, 100}),
			},
			visible: []spaceWindowRecord{
				spaceRec(101, 42, Rect{0, 20, 100, 100}),
				spaceRec(103, 42, Rect{1, 20, 100, 100}),
			},
			tolerance: 0.5,
			want:      []int{0, 1},
		},
		{
			name: "identified same-frame window takes its own record and the ID-less twin takes the other",
			candidates: []spaceCandidate{
				spaceIDCand(101, 42, shared),
				spacePIDCand(42, shared),
				spaceIDCand(999, 42, shared),
			},
			visible: []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(102, 42, shared)},
			want:    []int{0, 1},
		},
		{
			name: "ID-less window dropped when identified claims leave no record",
			candidates: []spaceCandidate{
				spaceIDCand(101, 42, shared),
				spacePIDCand(42, shared),
				spaceIDCand(999, 42, shared),
			},
			visible: []spaceWindowRecord{spaceRec(101, 42, shared)},
			want:    []int{0},
		},
		{
			name: "focused ID-less window keeps its place when a twin competes for the record",
			candidates: []spaceCandidate{
				spaceFocused(spacePIDCand(42, Rect{300.5, 20, 200.5, 200})),
				spacePIDCand(42, Rect{300.5, 20, 200.5, 200}),
			},
			visible:   []spaceWindowRecord{spaceRec(101, 42, Rect{301, 20, 201, 200})},
			tolerance: 0.5,
			want:      []int{0},
		},
		{
			name:       "candidate order is preserved",
			candidates: []spaceCandidate{spaceIDCand(103, 42, covered), spacePIDCand(42, shared), spaceIDCand(101, 42, shared)},
			visible:    []spaceWindowRecord{spaceRec(101, 42, shared), spaceRec(201, 42, shared), spaceRec(103, 42, covered)},
			want:       []int{0, 1, 2},
		},
		{
			name:       "no candidates selects nothing",
			candidates: nil,
			visible:    []spaceWindowRecord{spaceRec(101, 42, shared)},
			want:       []int{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := selectCurrentSpaceWindows(tc.candidates, tc.visible, tc.tolerance)
			require.Equalf(t, tc.want, got, "selected %v; want %v", got, tc.want)
		})
	}
}

func TestUnclaimedRecords(t *testing.T) {
	shared := Rect{10, 20, 200, 200}
	visible := []spaceWindowRecord{
		spaceRec(101, 42, shared),
		spaceRec(201, 42, shared),
		spaceRec(201, 42, shared),
		spaceRec(202, 42, shared),
	}
	got := unclaimedRecords(visible, map[uint32]bool{101: true})
	require.Equal(t, []spaceWindowRecord{spaceRec(201, 42, shared), spaceRec(202, 42, shared)}, got)
}

func TestIdlessCandidateIndices(t *testing.T) {
	shared := Rect{10, 20, 200, 200}
	candidates := []spaceCandidate{
		spaceIDCand(101, 42, shared),
		spacePIDCand(42, shared),
		{frame: shared},
		spaceFocused(spacePIDCand(42, shared)),
	}
	require.Equal(t, []int{1, 3}, idlessCandidateIndices(candidates))
}

func TestMaximumMatchingReroutesEarlierPair(t *testing.T) {
	// Candidate 0 first takes record 0. Candidate 1 can only use record 0, so
	// candidate 0 is moved to record 1 along an augmenting path.
	matches := [][]int{{0, 1}, {0}}
	matchedCGForAX, matchedAXForCG := maximumMatching(matches, 2)
	require.Equal(t, []int{1, 0}, matchedCGForAX)
	require.Equal(t, []int{1, 0}, matchedAXForCG)
}

func TestMaximumMatchingLeavesSurplusUnpaired(t *testing.T) {
	matches := [][]int{{0}, {0}}
	matchedCGForAX, matchedAXForCG := maximumMatching(matches, 1)
	require.Equal(t, []int{0, noPartner}, matchedCGForAX)
	require.Equal(t, []int{0}, matchedAXForCG)
}

func TestOptionalMatches(t *testing.T) {
	cases := []struct {
		name    string
		matches [][]int
		cgForAX []int
		axForCG []int
		want    []bool
	}{
		{
			name:    "fully paired candidates are all established",
			matches: [][]int{{0, 1}, {0}},
			cgForAX: []int{1, 0},
			axForCG: []int{1, 0},
			want:    []bool{false, false},
		},
		{
			name:    "unpaired candidate and the one it competes with are both optional",
			matches: [][]int{{0}, {0}},
			cgForAX: []int{0, noPartner},
			axForCG: []int{0},
			want:    []bool{true, true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, optionalMatches(tc.matches, tc.cgForAX, tc.axForCG))
		})
	}
}
