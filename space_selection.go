package main

import "math"

// spaceCandidate is one window that tile-rows and tile-columns may arrange. The
// window ID and process ID are optional: macOS does not vend an ID for every
// window, and a process ID is needed to match an ID-less window to a CG record.
type spaceCandidate struct {
	frame    Rect
	windowID optional[uint32]
	pid      optional[int]
	focused  bool
}

// spaceWindowRecord is one on-screen window from the CG window list.
type spaceWindowRecord struct {
	id    uint32
	pid   int
	frame Rect
}

// spaceFrameTolerance is the frame tolerance in points for matching an ID-less
// window to a CG record. Upstream uses one backing pixel, 1/backingScaleFactor.
// This project does not read the backing scale, so it uses one point.
const spaceFrameTolerance = 1.0

// noPartner marks a window or record that a matching leaves unpaired.
const noPartner = -1

// visibleWindowLister is implemented by the provider when it can list the
// on-screen windows. ok is false when the list is unavailable, in which case no
// Space filtering is applied.
type visibleWindowLister interface {
	VisibleWindowRecords() ([]spaceWindowRecord, bool)
}

// selectCurrentSpaceWindows returns the indices of the candidates that lie on
// the current Space, in their original order. It ports upstream's
// selectCurrentSpaceWindows. The focused window is always kept. A window with
// an ID is kept when that ID is on screen. A window without an ID is kept only
// when it is established: a maximum one-to-one matching of such windows to the
// CG records not claimed by an identified window (same PID, frames within
// tolerance) uses it, and no other maximum matching could leave it unmatched.
// Duplicate CG IDs count once. A negative tolerance is treated as zero.
func selectCurrentSpaceWindows(candidates []spaceCandidate, visible []spaceWindowRecord, tolerance float64) []int {
	visibleIDs := visibleWindowIDs(visible)
	identified := identifiedWindowIDs(candidates, visibleIDs)
	unmatched := unclaimedRecords(visible, identified)

	idless := idlessCandidateIndices(candidates)
	matches := idlessCandidateMatches(candidates, idless, unmatched, tolerance)
	matchedCGForAX, matchedAXForCG := maximumMatching(matches, len(unmatched))
	optional := optionalMatches(matches, matchedCGForAX, matchedAXForCG)

	established := make([]bool, len(candidates))
	for ax, index := range idless {
		established[index] = matchedCGForAX[ax] != noPartner && !optional[ax]
	}
	return keepOnCurrentSpace(candidates, visibleIDs, established)
}

// visibleWindowIDs returns the set of window IDs in the CG records.
func visibleWindowIDs(visible []spaceWindowRecord) map[uint32]bool {
	ids := make(map[uint32]bool, len(visible))
	for _, record := range visible {
		ids[record.id] = true
	}
	return ids
}

// identifiedWindowIDs returns the IDs of the candidates that carry an ID that is
// on screen. These IDs claim their CG records, so no ID-less window may match them.
func identifiedWindowIDs(candidates []spaceCandidate, visibleIDs map[uint32]bool) map[uint32]bool {
	identified := make(map[uint32]bool)
	for _, candidate := range candidates {
		if id, ok := candidate.windowID.get(); ok && visibleIDs[id] {
			identified[id] = true
		}
	}
	return identified
}

// unclaimedRecords returns the CG records that no identified window claims, with
// one record kept per ID, in their original order.
func unclaimedRecords(visible []spaceWindowRecord, identified map[uint32]bool) []spaceWindowRecord {
	var unmatched []spaceWindowRecord
	seen := make(map[uint32]bool)
	for _, record := range visible {
		if identified[record.id] || seen[record.id] {
			continue
		}
		seen[record.id] = true
		unmatched = append(unmatched, record)
	}
	return unmatched
}

// idlessCandidateIndices returns the indices of the candidates that have a
// process ID but no window ID, in their original order.
func idlessCandidateIndices(candidates []spaceCandidate) []int {
	var idless []int
	for index, candidate := range candidates {
		if !candidate.windowID.isSet() && candidate.pid.isSet() {
			idless = append(idless, index)
		}
	}
	return idless
}

// idlessCandidateMatches lists, for each ID-less candidate (by its position in
// idless), the positions in unmatched whose process ID and frame agree with it.
func idlessCandidateMatches(candidates []spaceCandidate, idless []int, unmatched []spaceWindowRecord, tolerance float64) [][]int {
	matches := make([][]int, len(idless))
	for ax, index := range idless {
		candidate := candidates[index]
		pid, _ := candidate.pid.get()
		for cg, record := range unmatched {
			if record.pid == pid && framesMatch(record.frame, candidate.frame, tolerance) {
				matches[ax] = append(matches[ax], cg)
			}
		}
	}
	return matches
}

// maximumMatching pairs ID-less candidates with CG records so that as many
// pairs as possible are formed, using augmenting paths. It returns the record
// paired with each candidate and the candidate paired with each record, with
// noPartner marking an unpaired entry.
func maximumMatching(matches [][]int, recordCount int) (matchedCGForAX, matchedAXForCG []int) {
	matchedAXForCG = make([]int, recordCount)
	for cg := range matchedAXForCG {
		matchedAXForCG[cg] = noPartner
	}
	for ax := range matches {
		augmentMatch(matches, matchedAXForCG, ax, make([]bool, recordCount))
	}

	matchedCGForAX = make([]int, len(matches))
	for ax := range matchedCGForAX {
		matchedCGForAX[ax] = noPartner
	}
	for cg, ax := range matchedAXForCG {
		if ax != noPartner {
			matchedCGForAX[ax] = cg
		}
	}
	return matchedCGForAX, matchedAXForCG
}

// augmentMatch tries to pair candidate ax with one of its records, rerouting
// earlier pairs along an augmenting path when needed. seenCG marks the records
// already visited on this search.
func augmentMatch(matches [][]int, matchedAXForCG []int, ax int, seenCG []bool) bool {
	for _, cg := range matches[ax] {
		if seenCG[cg] {
			continue
		}
		seenCG[cg] = true
		previousAX := matchedAXForCG[cg]
		if previousAX == noPartner || augmentMatch(matches, matchedAXForCG, previousAX, seenCG) {
			matchedAXForCG[cg] = ax
			return true
		}
	}
	return false
}

// optionalMatches reports, for each ID-less candidate, whether it could be left
// unpaired by another maximum matching. An alternating path from an unpaired
// candidate that reaches it makes it optional.
func optionalMatches(matches [][]int, matchedCGForAX, matchedAXForCG []int) []bool {
	optional := make([]bool, len(matches))
	var queue []int
	for ax := range matches {
		if matchedCGForAX[ax] == noPartner {
			optional[ax] = true
			queue = append(queue, ax)
		}
	}
	for next := 0; next < len(queue); next++ {
		ax := queue[next]
		for _, cg := range matches[ax] {
			if cg == matchedCGForAX[ax] {
				continue
			}
			if otherAX := matchedAXForCG[cg]; otherAX != noPartner && !optional[otherAX] {
				optional[otherAX] = true
				queue = append(queue, otherAX)
			}
		}
	}
	return optional
}

// keepOnCurrentSpace returns, in order, the candidates that stay on the current
// Space. The focused window is always kept, an identified window is kept when
// its ID is on screen, and an ID-less window is kept when established reports it.
func keepOnCurrentSpace(candidates []spaceCandidate, visibleIDs map[uint32]bool, established []bool) []int {
	keep := make([]int, 0, len(candidates))
	for index, candidate := range candidates {
		id, identified := candidate.windowID.get()
		switch {
		case candidate.focused:
			keep = append(keep, index)
		case identified:
			if visibleIDs[id] {
				keep = append(keep, index)
			}
		case established[index]:
			keep = append(keep, index)
		}
	}
	return keep
}

// framesMatch reports whether each of the origin and size components agrees to
// within tolerance. The components are compared separately, not by far edges,
// because AX and CG round position and size independently.
func framesMatch(first, second Rect, tolerance float64) bool {
	if !(tolerance > 0) {
		tolerance = 0
	}
	return math.Abs(first.X-second.X) <= tolerance &&
		math.Abs(first.Y-second.Y) <= tolerance &&
		math.Abs(first.Width-second.Width) <= tolerance &&
		math.Abs(first.Height-second.Height) <= tolerance
}

// windowsOnCurrentSpace keeps the windows that selectCurrentSpaceWindows keeps,
// in their order. The focused window is recognised with Same. A window's ID and
// process ID come from its optional windowID and ProcessIdentifier methods. The
// caller supplies the CG records, which upstream takes with the same snapshot
// as the Accessibility enumeration.
func windowsOnCurrentSpace(windows []historyWindow, focused historyWindow, visible []spaceWindowRecord) []historyWindow {
	candidates := make([]spaceCandidate, len(windows))
	for index, window := range windows {
		candidate := spaceCandidate{frame: window.Frame(), focused: focused != nil && window.Same(focused)}
		// A derived stand-in is never on screen, so it is not an ID for this filter. The
		// window is matched by process ID and frame instead, as an ID-less window is.
		if identified, ok := window.(interface{ windowID() (uint32, bool) }); ok {
			if id, known := identified.windowID(); known && !isDerivedWindowID(id) {
				candidate.windowID = some(id)
			}
		}
		if process, ok := window.(interface{ ProcessIdentifier() int }); ok {
			if pid := process.ProcessIdentifier(); pid > 0 {
				candidate.pid = some(pid)
			}
		}
		candidates[index] = candidate
	}
	keep := selectCurrentSpaceWindows(candidates, visible, spaceFrameTolerance)
	out := make([]historyWindow, 0, len(keep))
	for _, index := range keep {
		out = append(out, windows[index])
	}
	return out
}
