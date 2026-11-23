package main

import "math"

// spaceCandidate is one window that tile-rows and tile-columns may arrange. The
// window ID and process ID are optional: macOS does not vend an ID for every
// window, and a process ID is needed to match an ID-less window to a CG record.
type spaceCandidate struct {
	frame    Rect
	windowID uint32
	hasID    bool
	pid      int
	hasPID   bool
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
	visibleIDs := make(map[uint32]bool, len(visible))
	for _, record := range visible {
		visibleIDs[record.id] = true
	}
	identified := make(map[uint32]bool)
	for _, candidate := range candidates {
		if candidate.hasID && visibleIDs[candidate.windowID] {
			identified[candidate.windowID] = true
		}
	}

	// unmatched holds the CG records no identified window claims, one per ID.
	var unmatched []spaceWindowRecord
	seen := make(map[uint32]bool)
	for _, record := range visible {
		if identified[record.id] || seen[record.id] {
			continue
		}
		seen[record.id] = true
		unmatched = append(unmatched, record)
	}

	// idless holds the candidate indices that have a PID but no ID.
	var idless []int
	for index, candidate := range candidates {
		if !candidate.hasID && candidate.hasPID {
			idless = append(idless, index)
		}
	}
	matches := make([][]int, len(idless))
	for ax, index := range idless {
		candidate := candidates[index]
		for cg, record := range unmatched {
			if record.pid == candidate.pid && framesMatch(record.frame, candidate.frame, tolerance) {
				matches[ax] = append(matches[ax], cg)
			}
		}
	}

	// Maximum bipartite matching by augmenting paths. -1 marks a CG record
	// with no partner.
	matchedAXForCG := make([]int, len(unmatched))
	for cg := range matchedAXForCG {
		matchedAXForCG[cg] = -1
	}
	var augment func(ax int, seenCG []bool) bool
	augment = func(ax int, seenCG []bool) bool {
		for _, cg := range matches[ax] {
			if seenCG[cg] {
				continue
			}
			seenCG[cg] = true
			previousAX := matchedAXForCG[cg]
			if previousAX == -1 || augment(previousAX, seenCG) {
				matchedAXForCG[cg] = ax
				return true
			}
		}
		return false
	}
	for ax := range matches {
		augment(ax, make([]bool, len(unmatched)))
	}

	matchedCGForAX := make([]int, len(matches))
	for ax := range matchedCGForAX {
		matchedCGForAX[ax] = -1
	}
	for cg, ax := range matchedAXForCG {
		if ax >= 0 {
			matchedCGForAX[ax] = cg
		}
	}

	// An AX window is optional when an alternating path from an unmatched AX
	// window reaches it, so another maximum matching could leave it unmatched.
	optional := make([]bool, len(matches))
	var queue []int
	for ax := range matches {
		if matchedCGForAX[ax] == -1 {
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
			if otherAX := matchedAXForCG[cg]; otherAX >= 0 && !optional[otherAX] {
				optional[otherAX] = true
				queue = append(queue, otherAX)
			}
		}
	}

	established := make([]bool, len(candidates))
	for ax, index := range idless {
		established[index] = matchedCGForAX[ax] >= 0 && !optional[ax]
	}

	keep := make([]int, 0, len(candidates))
	for index, candidate := range candidates {
		switch {
		case candidate.focused:
			keep = append(keep, index)
		case candidate.hasID:
			if visibleIDs[candidate.windowID] {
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
				candidate.windowID, candidate.hasID = id, true
			}
		}
		if process, ok := window.(interface{ ProcessIdentifier() int }); ok {
			if pid := process.ProcessIdentifier(); pid > 0 {
				candidate.pid, candidate.hasPID = pid, true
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
