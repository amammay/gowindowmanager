package main

import (
	"math"
	"slices"
)

// stackSizeTolerance mirrors StackBadgeGeometry.sizeTolerance: how far a
// window's width or height can differ from the reference window's and still
// count as the same size when stacks are limited to one size. Terminals resize
// in character-cell steps, so two of them snapped to the same area can come out
// a cell apart.
const stackSizeTolerance = 24.0

// stackCycleTolerance mirrors the tolerance StackCycleManager passes to the
// cascade geometry: the slack, in points, for rounding in window origins when
// deciding whether a window is cascaded from an anchor.
const stackCycleTolerance = 4.0

// stackWindowID is a CGWindowID: the system's identifier for one window.
type stackWindowID uint32

// stackCycleWindow is one entry of the window list a stack is found in. The
// list is front to back and already filtered to the windows a cycle may raise.
type stackCycleWindow struct {
	ID    stackWindowID
	PID   int
	Frame Rect
}

// stackCycleSession is one run of presses through a stack, which lasts while
// the focus stays on one of the stack's windows. It mirrors
// StackCycleManager.Session.
type stackCycleSession struct {
	// Anchor is the frame the stack is measured against, fixed for the session.
	// Measuring against each newly raised window instead would let the stack
	// drift when sizes differ within the tolerance, dropping windows at the far
	// end.
	Anchor Rect
	// Ring is the stack's windows in the order being cycled, front to back as
	// first seen. Raising reshuffles the z-order, so the order being walked has
	// to be remembered rather than re-read.
	Ring []stackWindowID
	// Cursor is the window the last press chose. The next press steps on from
	// here rather than from whatever is in front, because raises can still be in
	// flight, can land partway through a run of presses, or can be refused by the
	// app, and none of that should change where the walk goes.
	Cursor stackWindowID
}

// stackIsSameSize reports whether a frame's width and height are each within
// tolerance of the reference's. It mirrors StackBadgeGeometry.isSameSize.
func stackIsSameSize(frame, reference Rect, tolerance float64) bool {
	return math.Abs(frame.Width-reference.Width) <= tolerance &&
		math.Abs(frame.Height-reference.Height) <= tolerance
}

// stackCascadeRange is how far from a stack's anchor a window's origin can sit
// and still be in the stack: every cascade step the overlap offset can take,
// plus tolerance for rounding. The offset size is floored at one point and the
// cascade count is clamped to 1...5, as the settings allow, so a bad setting
// cannot collapse the range to nothing or stretch it past the cascade the
// cycle is built for. It mirrors StackBadgeGeometry.cascadeRange.
func stackCascadeRange(offsetSize float64, maxCascade int, tolerance float64) float64 {
	return math.Max(offsetSize, 1)*float64(min(5, max(1, maxCascade))) + tolerance
}

// stackClusterIndices returns the indices of the origins in the cascade
// cluster whose left anchor is anchor. The overlap offset cascades diagonally:
// +x always, but y can run either way, so the y window is symmetric. Only the
// anchor's left edge is checked against tolerance, so a window a few points
// left of the anchor still counts as rounding, while anything further left is
// a different stack. It mirrors StackBadgeGeometry.clusterIndices.
func stackClusterIndices(anchor Point, origins []Point, cascadeRange, tolerance float64) []int {
	var indices []int
	for index, origin := range origins {
		dx := origin.X - anchor.X
		dy := origin.Y - anchor.Y
		if dx >= -tolerance && dx <= cascadeRange && dy >= -cascadeRange && dy <= cascadeRange {
			indices = append(indices, index)
		}
	}
	return indices
}

// stackClusterAnchor returns the index of the anchor of the stack member
// belongs to. The densest cluster that includes member wins, so an unrelated
// neighbor cannot pull the member into a smaller stack. A tie goes to the
// earliest anchor: a later one replaces the best only with a strictly larger
// cluster. It mirrors StackBadgeGeometry.clusterAnchor.
func stackClusterAnchor(member int, origins []Point, cascadeRange, tolerance float64) (int, bool) {
	bestAnchor, bestCount := -1, 0
	for anchor := range origins {
		cluster := stackClusterIndices(origins[anchor], origins, cascadeRange, tolerance)
		if !slices.Contains(cluster, member) {
			continue
		}
		if len(cluster) > bestCount {
			bestAnchor, bestCount = anchor, len(cluster)
		}
	}
	return bestAnchor, bestAnchor >= 0
}

// stackOrigins returns the top-left origin of each frame, in order.
func stackOrigins(frames []Rect) []Point {
	origins := make([]Point, len(frames))
	for index, frame := range frames {
		origins[index] = Point{X: frame.X, Y: frame.Y}
	}
	return origins
}

// stackAnchor returns the frame the stack holding frames[member] is measured
// from, as the cycle measures it: the left anchor of the densest cascade cluster
// holding the member, at the member's size. A nil sizeTolerance clusters every
// frame, while a non-nil one clusters only frames of the member's size, so a
// denser group of other sizes at the same corner cannot claim the member. It
// mirrors StackBadgeGeometry.stackAnchor, with the optional size tolerance as a
// pointer so nil keeps the upstream meaning of "no size filter".
func stackAnchor(member int, frames []Rect, cascadeRange, tolerance float64, sizeTolerance *float64) (Rect, bool) {
	if member < 0 || member >= len(frames) {
		return Rect{}, false
	}
	reference := frames[member]
	var pool []int
	for index, frame := range frames {
		if sizeTolerance == nil || stackIsSameSize(frame, reference, *sizeTolerance) {
			pool = append(pool, index)
		}
	}
	origins := make([]Point, len(pool))
	poolMember := -1
	for poolIndex, index := range pool {
		origins[poolIndex] = Point{X: frames[index].X, Y: frames[index].Y}
		if index == member {
			poolMember = poolIndex
		}
	}
	if poolMember < 0 {
		return Rect{}, false
	}
	anchor, ok := stackClusterAnchor(poolMember, origins, cascadeRange, tolerance)
	if !ok {
		return Rect{}, false
	}
	return Rect{X: origins[anchor].X, Y: origins[anchor].Y, Width: reference.Width, Height: reference.Height}, true
}

// stackMembers returns the indices of the frames stacked at anchor: those in
// the cascade cluster whose left anchor is the anchor's origin and, when
// sizeTolerance is non-nil, within it of the anchor's size. Without the size
// filter any size counts, so a maximized window that shares a half's corner is
// stacked with the half. It mirrors StackBadgeGeometry.stackMembers.
func stackMembers(anchor Rect, frames []Rect, cascadeRange, tolerance float64, sizeTolerance *float64) []int {
	cluster := stackClusterIndices(Point{X: anchor.X, Y: anchor.Y}, stackOrigins(frames), cascadeRange, tolerance)
	var members []int
	for _, index := range cluster {
		if sizeTolerance == nil || stackIsSameSize(frames[index], anchor, *sizeTolerance) {
			members = append(members, index)
		}
	}
	return members
}

// stackSessionFocus returns the window a press counts as focused. A window
// under the pointer stays under it while the walk raises the others, so if it
// counted, the walk would treat it as already in front and skip it; the front
// window of its stack counts instead. The stack is only computed when it is
// needed. It mirrors StackCycleManager.sessionFocus, returning false where the
// upstream optional is nil.
func stackSessionFocus(window stackWindowID, isFocused bool, stack func() []stackWindowID) (stackWindowID, bool) {
	if isFocused {
		return window, true
	}
	ids := stack()
	if len(ids) == 0 {
		return 0, false
	}
	return ids[0], true
}

// stackCycleTarget returns the window to raise after from, and the ring to
// remember for the press after. stack is front to back. The previous ring
// carries on only while it holds exactly the same windows, with the same
// count; otherwise the current order starts a new ring. A stack of fewer than
// two windows has nothing to cycle, and a from that is not in the ring has no
// step to take, so both return false.
//
// Forward raises the window behind from in ring order, going round from the
// back: from [A, B, C] it raises C, then B, then A. Backward goes the other way,
// raising B, then C, then A. It mirrors StackCycleManager.target.
func stackCycleTarget(stack []stackWindowID, from stackWindowID, previousRing []stackWindowID, forward bool) (stackWindowID, []stackWindowID, bool) {
	if len(stack) < 2 {
		return 0, nil, false
	}

	ring := stack
	if len(previousRing) == len(stack) && sameStackIDSet(previousRing, stack) {
		ring = previousRing
	}
	index := slices.Index(ring, from)
	if index < 0 {
		return 0, nil, false
	}

	step := 1
	if forward {
		step = -1
	}
	targetIndex := (index + step + len(ring)) % len(ring)
	return ring[targetIndex], ring, true
}

// sameStackIDSet reports whether a and b hold the same windows, in any order.
// It compares membership rather than sorted contents, matching the upstream
// Set comparison.
func sameStackIDSet(a, b []stackWindowID) bool {
	for _, id := range a {
		if !slices.Contains(b, id) {
			return false
		}
	}
	for _, id := range b {
		if !slices.Contains(a, id) {
			return false
		}
	}
	return true
}

// stackNextSession returns the session after one press, whose Cursor is the
// window to raise, or nil when the focused window has nothing stacked with it.
// stackFor returns the ids of the windows stacked at an anchor frame, front to
// back, and freshAnchor is the anchor a new session starts from.
//
// raiseInFlight says whether the last press's raise may not have landed yet.
// While it has not, the focused window is stale and says nothing about where
// the walk is. It mirrors StackCycleManager.nextSession.
func stackNextSession(focused stackWindowID, freshAnchor Rect, previous *stackCycleSession, forward, raiseInFlight bool, stackFor func(Rect) []stackWindowID) *stackCycleSession {
	if previous != nil && slices.Contains(previous.Ring, focused) {
		stack := stackFor(previous.Anchor)
		if slices.Contains(stack, focused) {
			// If the window last chosen has gone, carry on from the focused one.
			from := focused
			if slices.Contains(stack, previous.Cursor) {
				from = previous.Cursor
			}
			if target, ring, ok := stackCycleTarget(stack, from, previous.Ring, forward); ok {
				// The user brought a stacked window forward by hand, and the walk has
				// reached it. Raising it again would look like the press did nothing,
				// so step past it.
				if !raiseInFlight && target == focused {
					if skipped, skippedRing, ok := stackCycleTarget(stack, focused, ring, forward); ok {
						target, ring = skipped, skippedRing
					}
				}
				return &stackCycleSession{Anchor: previous.Anchor, Ring: ring, Cursor: target}
			}
		}
	}

	stack := stackFor(freshAnchor)
	target, ring, ok := stackCycleTarget(stack, focused, nil, forward)
	if !ok {
		return nil
	}
	return &stackCycleSession{Anchor: freshAnchor, Ring: ring, Cursor: target}
}

// stackCycleShape is the stack settings that decide which windows form a stack:
// the cascade offset and depth, and whether a stack holds only same-size windows.
type stackCycleShape struct {
	OffsetSize   float64
	MaxCascade   int
	SameSizeOnly bool
}

// stackCyclePlanRequest is one planStackCycle call: the windows the cycle may
// raise, the focused window, the stack settings and the walk that the previous
// press left, if any.
type stackCyclePlanRequest struct {
	Forward bool
	// Windows is front to back and already filtered to the windows a cycle may raise.
	Windows []stackCycleWindow
	Focused stackWindowID
	// WindowIsFocused is false when the focused window is the window under the
	// pointer, which then picks the stack in place of the focused window.
	WindowIsFocused bool
	Shape           stackCycleShape
	// Previous is the walk the previous press left, or nil for a fresh walk.
	Previous      *stackCycleSession
	RaiseInFlight bool
}

// planStackCycle composes the stack pieces the way StackCycleManager.cycle does
// once it has the window list; the caller supplies the native data. The focused
// window picks the stack, unless the request's WindowIsFocused is false.
//
// It returns the session to remember for the next press, the window to raise,
// and the sorted, deduplicated PIDs of the windows in the ring, which the caller
// uses to decide which apps the walk may activate. When ok is false the next
// session is nil, and the caller should drop any remembered session, as the
// upstream fail path does.
//
// The upstream sessionSameSizeOnly reset is not handled here. When the
// same-size setting changes, the caller must clear its previous session before
// passing it in.
func planStackCycle(req stackCyclePlanRequest) (*stackCycleSession, stackCycleWindow, []int, bool) {
	windows := req.Windows
	cascadeRange := stackCascadeRange(req.Shape.OffsetSize, req.Shape.MaxCascade, stackCycleTolerance)
	var sizeTolerance *float64
	if req.Shape.SameSizeOnly {
		size := float64(stackSizeTolerance)
		sizeTolerance = &size
	}

	frames := make([]Rect, len(windows))
	for index, window := range windows {
		frames[index] = window.Frame
	}
	stackFor := func(anchor Rect) []stackWindowID {
		members := stackMembers(anchor, frames, cascadeRange, stackCycleTolerance, sizeTolerance)
		ids := make([]stackWindowID, len(members))
		for position, index := range members {
			ids[position] = windows[index].ID
		}
		return ids
	}

	// Only a window the cycle could raise can anchor a stack.
	focusedIndex := slices.IndexFunc(windows, func(window stackCycleWindow) bool { return window.ID == req.Focused })
	if focusedIndex < 0 {
		return nil, stackCycleWindow{}, nil, false
	}
	anchor, ok := stackAnchor(focusedIndex, frames, cascadeRange, stackCycleTolerance, sizeTolerance)
	if !ok {
		return nil, stackCycleWindow{}, nil, false
	}
	focus, ok := stackSessionFocus(req.Focused, req.WindowIsFocused, func() []stackWindowID { return stackFor(anchor) })
	if !ok {
		return nil, stackCycleWindow{}, nil, false
	}
	next := stackNextSession(focus, anchor, req.Previous, req.Forward, req.RaiseInFlight, stackFor)
	if next == nil {
		return nil, stackCycleWindow{}, nil, false
	}

	targetIndex := slices.IndexFunc(windows, func(window stackCycleWindow) bool { return window.ID == next.Cursor })
	if targetIndex < 0 {
		return nil, stackCycleWindow{}, nil, false
	}
	return next, windows[targetIndex], stackRingPIDs(windows, next.Ring), true
}

// stackRingPIDs is the sorted, deduplicated PIDs of the windows in ring.
func stackRingPIDs(windows []stackCycleWindow, ring []stackWindowID) []int {
	var pids []int
	for _, window := range windows {
		if slices.Contains(ring, window.ID) && !slices.Contains(pids, window.PID) {
			pids = append(pids, window.PID)
		}
	}
	slices.Sort(pids)
	return pids
}
