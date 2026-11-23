package main

import (
	"math"
	"sort"
)

// This file ports Rectangle's GridTiling (MultiWindow/GridTiling.swift) and the
// band-ordering helper orderForBandTiling to logical points.
//
// Deliberate differences from upstream:
//   - Arithmetic is in integer points, not backing pixels. This package has no
//     backing scale factor, so Bounds edges are rounded points.
//   - Coordinates are Y-down, as everywhere else in this package. Upstream lays
//     row bands from the top of a Y-up space; here the first row band sits at the
//     smallest Y and the first column band at the smallest X, so the visual order
//     is the same.
//   - Window identity is not stored. A State keeps only the achieved frames in
//     window order, and a repeat is recognised by equal positional frames and an
//     equal window count. Upstream matches by window identity, so two windows
//     that swap places with identical frames would be treated as unchanged here.
//   - Constraints come from the caller. This project cannot read a window's
//     minimum size or whether it is resizable, so the caller supplies resizable
//     constraints from zero to the extent of the display, and apply learns the
//     clamps an application actually enforces from achieved frames.

// gridDirection selects row bands (tile-rows) or column bands (tile-columns).
type gridDirection int

const (
	gridRows gridDirection = iota
	gridColumns
)

func (d gridDirection) cross() gridDirection {
	if d == gridRows {
		return gridColumns
	}
	return gridRows
}

// gridConstraint is the size range one window accepts along one axis. A fixed
// constraint is an exact size; a resizable one is an inclusive range.
type gridConstraint struct {
	fixed            bool
	size             int
	minimum, maximum int
}

func fixedGridConstraint(size int) gridConstraint {
	return gridConstraint{fixed: true, size: size}
}

func resizableGridConstraint(minimum, maximum int) gridConstraint {
	return gridConstraint{minimum: minimum, maximum: maximum}
}

func (c gridConstraint) lowerBound() int {
	if c.fixed {
		return max(0, c.size)
	}
	return max(0, c.minimum)
}

func (c gridConstraint) upperBound() int {
	if c.fixed {
		return max(0, c.size)
	}
	return max(0, c.maximum)
}

// observing narrows a resizable range after the application accepted achieved
// where requested was asked for. A clamp that would leave an empty range is
// ignored; fixed constraints never change.
func (c gridConstraint) observing(achieved, requested int) gridConstraint {
	if c.fixed {
		return c
	}
	lower := c.minimum
	if achieved > requested {
		lower = max(c.minimum, achieved)
	}
	upper := c.maximum
	if achieved < requested {
		upper = min(c.maximum, achieved)
	}
	if lower <= upper {
		return resizableGridConstraint(lower, upper)
	}
	return c
}

// gridWindowConstraints holds one window's constraints on both axes.
type gridWindowConstraints struct {
	width, height gridConstraint
}

func (w gridWindowConstraints) along(d gridDirection) gridConstraint {
	if d == gridRows {
		return w.height
	}
	return w.width
}

func (w *gridWindowConstraints) setAlong(d gridDirection, c gridConstraint) {
	if d == gridRows {
		w.height = c
	} else {
		w.width = c
	}
}

// gridBounds is the work area in integer points, Y-down, with top < bottom and
// left < right.
type gridBounds struct {
	left, right, top, bottom int
}

// boundsOf rounds each edge of r to whole points, as upstream's Bounds does for
// backing pixels.
func boundsOf(r Rect) gridBounds {
	return gridBounds{
		left:   roundPoints(r.X),
		right:  roundPoints(r.X + r.Width),
		top:    roundPoints(r.Y),
		bottom: roundPoints(r.Y + r.Height),
	}
}

func roundPoints(v float64) int {
	return int(math.Round(v))
}

func (b gridBounds) extent(d gridDirection) int {
	if d == gridRows {
		return b.bottom - b.top
	}
	return b.right - b.left
}

func (b gridBounds) rect() Rect {
	return Rect{X: float64(b.left), Y: float64(b.top), Width: float64(b.right - b.left), Height: float64(b.bottom - b.top)}
}

// gridConstraintsFor seeds one window's constraints as upstream's
// tileWindowsInBands does, in integer points. A window that cannot be resized
// is fixed at its frame's rounded size. A resizable window may shrink to its
// minimum size, rounded up, and grow to the bounds. Without a minimum it may
// shrink to zero. A minimum above the bounds gives an inverted range, which
// GridTiling treats as infeasible rather than failing.
func gridConstraintsFor(traits coopWindowTraits, frame Rect, bounds gridBounds) gridWindowConstraints {
	if !traits.resizable {
		return gridWindowConstraints{
			width:  fixedGridConstraint(max(0, roundPoints(frame.Width))),
			height: fixedGridConstraint(max(0, roundPoints(frame.Height))),
		}
	}
	var minimum coopSize
	if traits.minimumSize != nil {
		minimum = *traits.minimumSize
	}
	return gridWindowConstraints{
		width:  resizableGridConstraint(ceilPoints(minimum.Width), bounds.extent(gridColumns)),
		height: resizableGridConstraint(ceilPoints(minimum.Height), bounds.extent(gridRows)),
	}
}

// ceilPoints rounds a point length up to a whole number, never below zero.
func ceilPoints(v float64) int {
	return max(0, int(math.Ceil(v)))
}

// gridSubdivisions lists the distinct stages for a window count and a limit on
// the windows per group. Each stage is the smallest subdivision that yields its
// group count, so neighbouring limits that produce the same grid appear once.
func gridSubdivisions(windowCount, limit int) []int {
	var result []int
	previousGroups := 0
	for subdivision := 1; subdivision <= min(windowCount, max(1, limit)); subdivision++ {
		groups := 1 + (windowCount-1)/subdivision
		if groups != previousGroups {
			result = append(result, subdivision)
			previousGroups = groups
		}
	}
	return result
}

// gridLayout is a planned set of frames in window order. feasible is false when
// the constraints could not all be met, in which case frames are equal targets.
type gridLayout struct {
	frames   []Rect
	feasible bool
}

// gridSpan is a half-open index range of windows.
type gridSpan struct{ lo, hi int }

// gridLayoutFor partitions the work area into groups along direction, sized by
// balanced breadths, then splits each group across the cross direction.
func gridLayoutFor(bounds gridBounds, direction gridDirection, subdivision int, constraints []gridWindowConstraints) gridLayout {
	count := len(constraints)
	groupCount := 1 + (count-1)/subdivision
	groups := make([]gridSpan, groupCount)
	offset := 0
	for index := range groups {
		population := count / groupCount
		if index < count%groupCount {
			population++
		}
		groups[index] = gridSpan{offset, offset + population}
		offset += population
	}
	// Every member of a group shares the group's breadth, so the group's range
	// is the intersection of its members' ranges along direction.
	groupConstraints := make([]gridConstraint, groupCount)
	for index, group := range groups {
		lower := constraints[group.lo].along(direction).lowerBound()
		upper := constraints[group.lo].along(direction).upperBound()
		for i := group.lo + 1; i < group.hi; i++ {
			lower = max(lower, constraints[i].along(direction).lowerBound())
			upper = min(upper, constraints[i].along(direction).upperBound())
		}
		groupConstraints[index] = resizableGridConstraint(lower, upper)
	}
	breadths, feasible := gridBalancedLengths(bounds.extent(direction), groupConstraints)
	groupFrames := gridBands(bounds, breadths, direction)
	var frames []Rect
	for index, group := range groups {
		crossConstraints := make([]gridConstraint, 0, group.hi-group.lo)
		for i := group.lo; i < group.hi; i++ {
			crossConstraints = append(crossConstraints, constraints[i].along(direction.cross()))
		}
		lengths, groupFeasible := gridBalancedLengths(bounds.extent(direction.cross()), crossConstraints)
		frames = append(frames, gridBands(boundsOf(groupFrames[index]), lengths, direction.cross())...)
		feasible = feasible && groupFeasible
	}
	return gridLayout{frames: frames, feasible: feasible}
}

// gridBands cuts bounds into consecutive bands of the given lengths. Row bands
// run downward from the top edge; column bands run rightward from the left edge.
func gridBands(bounds gridBounds, lengths []int, direction gridDirection) []Rect {
	rects := make([]Rect, len(lengths))
	next := bounds.top
	if direction == gridColumns {
		next = bounds.left
	}
	for index, length := range lengths {
		if direction == gridRows {
			rects[index] = Rect{X: float64(bounds.left), Y: float64(next), Width: float64(bounds.right - bounds.left), Height: float64(length)}
		} else {
			rects[index] = Rect{X: float64(next), Y: float64(bounds.top), Width: float64(length), Height: float64(bounds.bottom - bounds.top)}
		}
		next += length
	}
	return rects
}

// gridBalancedLengths equalises flexible bands within their limits, keeping
// fixed extents exact when feasible. Leftover points go to the earliest bands
// that can still grow. It returns equal targets and false when the limits
// cannot all be met.
func gridBalancedLengths(total int, constraints []gridConstraint) ([]int, bool) {
	if len(constraints) == 0 || total <= 0 {
		return nil, false
	}
	count := len(constraints)
	equal := make([]int, count)
	for index := range equal {
		equal[index] = total / count
		if index < total%count {
			equal[index]++
		}
	}
	lower := make([]int, count)
	upper := make([]int, count)
	lowerSum, upperSum := 0, 0
	for index, c := range constraints {
		lower[index] = c.lowerBound()
		upper[index] = c.upperBound()
		if lower[index] > upper[index] {
			return equal, false
		}
		lowerSum += lower[index]
		upperSum += upper[index]
	}
	if lowerSum > total || upperSum < total {
		return equal, false
	}

	// Find the highest common level whose clamped sum still fits in total.
	low, high := 0, total
	for low < high {
		middle := low + (high-low+1)/2
		required := 0
		for index := range lower {
			required += min(upper[index], max(lower[index], middle))
		}
		if required <= total {
			low = middle
		} else {
			high = middle - 1
		}
	}
	lengths := make([]int, count)
	sum := 0
	for index := range lengths {
		lengths[index] = min(upper[index], max(lower[index], low))
		sum += lengths[index]
	}
	remainder := total - sum
	for index := range lengths {
		if lengths[index] == low && lengths[index] < upper[index] && remainder > 0 {
			lengths[index]++
			remainder--
		}
	}
	return lengths, true
}

// unknownFrame marks a window whose placement could not be read back. A NaN
// origin never equals any frame, so the state never treats it as a match and
// the algorithm never learns a size restriction from it.
func unknownFrame() Rect {
	return Rect{X: math.NaN()}
}

func isUnknownFrame(r Rect) bool {
	return math.IsNaN(r.X)
}

// gridMatchTolerance is the per-edge slack, in points, used when recognising a
// repeat or an existing stage. It matches the native write verification, which
// accepts a frame within 2 points of the request, so a window the application
// placed a point off still counts as the planned layout.
const gridMatchTolerance = 2.0

// framesNear reports whether a and b hold the same number of frames, each
// within gridMatchTolerance of its counterpart on every edge.
func framesNear(a, b []Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		x, y := a[index], b[index]
		if !(math.Abs(x.X-y.X) <= gridMatchTolerance && math.Abs(x.Y-y.Y) <= gridMatchTolerance &&
			math.Abs(x.Width-y.Width) <= gridMatchTolerance && math.Abs(x.Height-y.Height) <= gridMatchTolerance) {
			return false
		}
	}
	return true
}

func framesEqual(a, b []Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

// gridState is one display's last grid placement, held in memory only. Frames
// are the achieved frames in window order; a failed placement is unknownFrame.
type gridState struct {
	direction   gridDirection
	subdivision int
	bounds      gridBounds
	frames      []Rect
}

// gridPerform chooses and applies one stage. Layout recognition uses
// gridMatchTolerance rather than upstream's exact backing-pixel equality,
// because a successful write records the requested frame, not a re-read one.
// A repeat of the last result, or an
// observed layout that is already the intended one, advances to the next stage;
// otherwise the active stage is reapplied. With no previous state, an observed
// layout that matches exactly one feasible stage advances from that stage,
// and any other layout starts at stage 1.
func gridPerform(observed []Rect, bounds gridBounds, direction gridDirection, limit int, constraints []gridWindowConstraints, previous *gridState, setFrame func(int, Rect) (Rect, bool)) gridState {
	count := len(observed)
	if count == 0 {
		return gridState{direction: direction, subdivision: 1, bounds: bounds}
	}
	stages := gridSubdivisions(count, limit)
	maximum := min(count, max(1, limit))
	var active int
	advance := false
	if previous != nil && previous.direction == direction {
		active = min(previous.subdivision, maximum)
		sameResult := previous.bounds == bounds && previous.subdivision <= maximum &&
			len(previous.frames) == count && framesNear(previous.frames, observed)
		intended := gridLayoutFor(bounds, direction, active, constraints)
		advance = sameResult || framesNear(intended.frames, observed)
	} else {
		var matches []int
		for _, stage := range stages {
			candidate := gridLayoutFor(bounds, direction, stage, constraints)
			if candidate.feasible && framesNear(candidate.frames, observed) {
				matches = append(matches, stage)
			}
		}
		if len(matches) == 1 {
			active = matches[0]
			advance = true
		} else {
			active = 1
		}
	}

	groupCount := 1 + (count-1)/active
	index := 0
	for i, stage := range stages {
		if 1+(count-1)/stage == groupCount {
			index = i
			break
		}
	}
	// Keep the actual subdivision across a changed set, even when it currently
	// has the same grouping as an earlier candidate.
	candidates := make([]int, len(stages))
	for step := range candidates {
		if step == 0 && !advance {
			candidates[step] = active
			continue
		}
		offset := step
		if advance {
			offset++
		}
		candidates[step] = stages[(index+offset)%len(stages)]
	}

	achieved := observed
	chosen := active
	for _, stage := range candidates {
		achieved = gridApply(achieved, bounds, direction, stage, constraints, setFrame)
		chosen = stage
		if !framesEqual(achieved, observed) {
			break
		}
	}
	return gridState{direction: direction, subdivision: chosen, bounds: bounds, frames: achieved}
}

// gridApply places one stage, then redistributes space after the application
// accepts a size other than the one requested. setFrame returns the achieved
// frame and whether a frame could be read back; an unread placement is never
// learned from. Windows already at their target are not written again.
func gridApply(observed []Rect, bounds gridBounds, direction gridDirection, subdivision int, initial []gridWindowConstraints, setFrame func(int, Rect) (Rect, bool)) []Rect {
	constraints := append([]gridWindowConstraints(nil), initial...)
	achieved := append([]Rect(nil), observed...)
	lastRequested := make([]Rect, len(constraints))
	requested := make([]bool, len(constraints))

	// Bound the retries for applications whose size rules depend on position.
	for pass := 0; pass < 4*len(constraints)+1; pass++ {
		allocation := gridLayoutFor(bounds, direction, subdivision, constraints)
		learned := false
		infeasible := false
		for index := range constraints {
			target := allocation.frames[index]
			if (!requested[index] || lastRequested[index] != target) && achieved[index] != target {
				frame, ok := setFrame(index, target)
				requested[index] = true
				lastRequested[index] = target
				if ok {
					achieved[index] = frame
				} else {
					achieved[index] = unknownFrame()
				}
				if allocation.feasible && !infeasible && ok {
					revised := constraints[index]
					revised.width = revised.width.observing(max(0, roundPoints(frame.Width)), roundPoints(target.Width))
					revised.height = revised.height.observing(max(0, roundPoints(frame.Height)), roundPoints(target.Height))
					if revised != constraints[index] {
						candidateConstraints := append([]gridWindowConstraints(nil), constraints...)
						candidateConstraints[index] = revised
						candidate := gridLayoutFor(bounds, direction, subdivision, candidateConstraints)
						if candidate.feasible {
							constraints = candidateConstraints
							allocation = candidate
							learned = true
						} else {
							infeasible = true
						}
					}
				}
			}
		}
		if !allocation.feasible || !learned {
			break
		}
	}
	return achieved
}

// gridOrder stably orders windows as orderForBandTiling does: by the leading
// edge along the band direction, then by the other edge. Rows sort by minY then
// minX; columns sort by minX then minY.
func gridOrder[T any](items []T, frame func(T) Rect, direction gridDirection) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := frame(items[i]), frame(items[j])
		primaryA, primaryB, secondaryA, secondaryB := a.Y, b.Y, a.X, b.X
		if direction == gridColumns {
			primaryA, primaryB, secondaryA, secondaryB = a.X, b.X, a.Y, b.Y
		}
		if primaryA != primaryB {
			return primaryA < primaryB
		}
		return secondaryA < secondaryB
	})
}
