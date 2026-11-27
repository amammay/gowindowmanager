package main

import (
	"math"
	"sort"
)

// This file is a pure port of the geometry half of upstream Rectangle's
// CooperativeCornerResize/CooperativeResizeCoordinator.swift: the statics that
// classify an action (axis, moved edge, side, corner, and whether a source may
// resize), the configured and cycle frames of the halves and corners, and the
// cleanup source and target selection that decides which window a departing
// cooperative window leaves behind. The runtime half of the coordinator (finding
// live windows, writing frames, history, and settling after refused writes) is in
// cooperative_coordinator.go, and nothing in this file touches a window.
//
// Coordinate space: as in cooperative_resize_plan.go, every frame here is in
// upstream's y-up Cocoa space (bottom-left origin, y growing upward). The
// "top" edge of a frame is therefore its maxY and the "bottom" edge its minY.
// The Go repo's placements are top-left; coopFlip converts a frame between the
// two spaces. Nothing in this file flips a frame on its own.
//
// Actions are named as in split_ratio.go ("left-half", "top-left", and so on).
// Upstream's WindowAction cases map one to one onto those names; any other name
// gives the zero answer that upstream's default branch gives.
//
// Configuration: upstream reads Defaults and ActiveSideSplitRatios inside each
// function. Here they arrive in coopGeometryConfig. Every function that
// upstream gives a gapSize parameter reads cfg.GapSize instead, because every
// upstream call site passes the same clamped gap (max(0, Defaults.gapSize)).
//
// Swift default arguments: cleanupTargetFrame's includeCycleTargets, candidates
// and gapSize defaults are not separate here. Callers pass them explicitly.
//
// Iteration order, tolerances and comparisons follow upstream. Swift's
// max(by:) keeps the first of equal elements and min(by:) also keeps the first
// (it replaces the result only when the new element is strictly less), so the
// Go loops below do the same.

// coopSide is the private Side of the coordinator: the screen edge an action
// anchors to. A corner anchors to two sides; axis selects which one counts as its
// moved side (see coopSideFor).
type coopSide int

const (
	coopSideLeft coopSide = iota
	coopSideRight
	coopSideTop
	coopSideBottom
)

// coopSource maps upstream's ExecutionSource onto the entry points of this repo.
// Upstream allows a cooperative resize only from a keyboard shortcut and from
// drag-to-snap. The other sources do not resize. One-shot CLI commands take none
// of these: they place through performOneShotPlacement, which has no window
// source and no history, so they never reach the coordinator.
type coopSource int

const (
	// coopSourceKeyboardShortcut is a listener hotkey (shortcuts.go) or a mouse
	// button shortcut (mouse_button.go), as upstream's are. Allowed.
	coopSourceKeyboardShortcut coopSource = iota
	// coopSourceMenuItem is a menu bar item (menu_actions.go). Not allowed.
	coopSourceMenuItem
	// coopSourceURL is a rectangle:// URL the listener received (url_action.go).
	// Not allowed.
	coopSourceURL
	// coopSourceDragToSnap is a drag-to-snap placement (snap_drag.go). Allowed.
	coopSourceDragToSnap
	// coopSourceTitleBar is a title bar double-click or drag (title_bar.go) or a
	// green button click (green_button.go). Not allowed.
	coopSourceTitleBar
	// coopSourceNewWindow is a new-window placement (new_window.go). Not allowed.
	coopSourceNewWindow
)

// coopHalfSplitSide is upstream's HalfSplitSide. Leading is the left side of a
// horizontal split and the top side of a vertical split; trailing is the right
// and bottom sides.
type coopHalfSplitSide int

const (
	coopHalfLeading coopHalfSplitSide = iota
	coopHalfTrailing
)

// coopGeometryConfig holds the settings that upstream reads from Defaults and
// ActiveSideSplitRatios while computing the frames in this file.
type coopGeometryConfig struct {
	// Split is the leading-side fraction of the horizontal and vertical splits for
	// the screen the frames are on. Upstream asks ActiveSideSplitRatios per screen,
	// so a caller passes the split of the screen it is computing for.
	Split sideSplit
	// CycleFractions are the selected cycle sizes as fractions, in cycling order
	// (CycleSize.sortedSelectedSizes). Callers resolve Defaults.cycleSizesIsChanged
	// themselves, with cycleSizeFractions for a selection and the default bits
	// (1/2, 2/3 and 1/3) otherwise.
	CycleFractions []float64
	// CornerAxis is Defaults.cornerCycleExpansionAxis, a corner expansion mode:
	// cornerCycleExpansionHorizontal, cornerCycleExpansionVertical or
	// cornerCycleExpansionDisplayOrientation. coopAxisFor resolves it per screen.
	CornerAxis int
	// GapSize is max(0, Defaults.gapSize).
	GapSize float64
	// SkipGapTopEdge is Defaults.skipGapTopEdge.
	SkipGapTopEdge bool
	// SubsequentResizes is Defaults.subsequentExecutionMode.resizes. It gates
	// whether the cycle sizes count as intended cleanup targets.
	SubsequentResizes bool
}

// coopCycleTargetFrame is upstream's private CooperativeCycleTargetFrame. The
// cycle size is identified by its fraction, which is unique within a selection.
type coopCycleTargetFrame struct {
	fraction    float64
	rawFrame    Rect
	gappedFrame Rect
}

// coopCycleLookAheadTarget is CooperativeCycleLookAheadTarget. The skipped and
// target sizes are cycle fractions, as in coopCycleTargetFrame.
type coopCycleLookAheadTarget struct {
	rawFrame             Rect
	gappedFrame          Rect
	skippedFraction      float64
	targetFraction       float64
	restrictedAdjacentID uint32
}

// coopFlip converts a frame between this repo's top-left space and upstream's
// y-up space. primaryTop is the y-up coordinate of the top edge of the primary
// display, which is its height when the primary display's origin is zero. The
// conversion is its own inverse. In y-up the frame's top is minY+height, so the
// new origin is primaryTop minus the old top.
func coopFlip(r Rect, primaryTop float64) Rect {
	return Rect{r.X, primaryTop - (r.Y + r.Height), r.Width, r.Height}
}

// coopAxisFor ports CooperativeResizeCoordinator.axis(for:screenFrame:). Corners
// use the configured corner expansion mode resolved for screen, left and right
// halves are horizontal, top and bottom halves are vertical. ok is false for
// every other action.
func coopAxisFor(action string, cfg coopGeometryConfig, screen Rect) (axis int, ok bool) {
	switch action {
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return cornerCycleAxisFor(cfg.CornerAxis, screen), true
	case "left-half", "right-half":
		return cornerCycleExpansionHorizontal, true
	case "top-half", "bottom-half":
		return cornerCycleExpansionVertical, true
	}
	return 0, false
}

// coopSideFor ports the private CooperativeResizeCoordinator.side(for:cornerAxis:).
// A corner anchors to its horizontal side when cornerAxis, the resolved corner
// expansion axis, is horizontal, and to its vertical side otherwise. ok is false
// for every other action.
func coopSideFor(action string, cornerAxis int) (side coopSide, ok bool) {
	horizontal := cornerAxis == cornerCycleExpansionHorizontal
	switch action {
	case "left-half":
		return coopSideLeft, true
	case "right-half":
		return coopSideRight, true
	case "top-half":
		return coopSideTop, true
	case "bottom-half":
		return coopSideBottom, true
	case "top-left":
		if horizontal {
			return coopSideLeft, true
		}
		return coopSideTop, true
	case "top-right":
		if horizontal {
			return coopSideRight, true
		}
		return coopSideTop, true
	case "bottom-left":
		if horizontal {
			return coopSideLeft, true
		}
		return coopSideBottom, true
	case "bottom-right":
		if horizontal {
			return coopSideRight, true
		}
		return coopSideBottom, true
	}
	return 0, false
}

// coopMovedEdgeFor ports CooperativeResizeCoordinator.movedEdge(for:axis:): the
// edge of the focused window that moves is the one opposite its anchored side.
// axis is the action's axis from coopAxisFor. ok is false for every action
// without a side.
func coopMovedEdgeFor(action string, axis int) (coopMovedEdge, bool) {
	side, ok := coopSideFor(action, axis)
	if !ok {
		return 0, false
	}
	switch side {
	case coopSideLeft:
		return coopEdgeRight, true
	case coopSideRight:
		return coopEdgeLeft, true
	case coopSideTop:
		return coopEdgeBottom, true
	default:
		return coopEdgeTop, true
	}
}

// coopIsCornerAction ports CooperativeResizeCoordinator.isCornerAction.
func coopIsCornerAction(action string) bool {
	switch action {
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return true
	}
	return false
}

// coopAllowsResize ports CooperativeResizeCoordinator.allowsResize(from:). Only
// the keyboard shortcut and drag-to-snap sources resize cooperatively.
func coopAllowsResize(source coopSource) bool {
	switch source {
	case coopSourceKeyboardShortcut, coopSourceDragToSnap:
		return true
	}
	return false
}

// coopFloorDimension ports HalfSplitFrameCalculation.floorDimension, which
// floors after adding a 1/10000 tolerance so that binary rounding does not drop a
// point.
func coopFloorDimension(value float64) float64 {
	return math.Floor(value + 0.0001)
}

// coopHorizontalRect ports HalfSplitFrameCalculation.horizontalRect: a column of
// the screen's full height, with its width the floored fraction of the screen's
// width. The leading column sits on the left and the trailing one on the right.
func coopHorizontalRect(screen Rect, side coopHalfSplitSide, fraction float64) Rect {
	r := screen
	r.Width = coopFloorDimension(screen.Width * fraction)
	if side == coopHalfTrailing {
		r.X = screen.stdMaxX() - r.Width
	}
	return r
}

// coopVerticalRect ports HalfSplitFrameCalculation.verticalRect in y-up space: a
// row of the screen's full width, with its height the floored fraction of the
// screen's height. The leading row sits at the top (its origin is maxY minus the
// height) and the trailing row at the bottom.
func coopVerticalRect(screen Rect, side coopHalfSplitSide, fraction float64) Rect {
	r := screen
	r.Height = coopFloorDimension(screen.Height * fraction)
	if side == coopHalfLeading {
		r.Y = screen.stdMaxY() - r.Height
	}
	return r
}

// coopCornerRect ports HalfSplitFrameCalculation.cornerRect: the x extent comes
// from the horizontal split and the y extent from the vertical split.
func coopCornerRect(screen Rect, horizontalSide, verticalSide coopHalfSplitSide, horizontalFraction, verticalFraction float64) Rect {
	h := coopHorizontalRect(screen, horizontalSide, horizontalFraction)
	v := coopVerticalRect(screen, verticalSide, verticalFraction)
	r := screen
	r.X, r.Width = h.X, h.Width
	r.Y, r.Height = v.Y, v.Height
	return r
}

// coopConfiguredActionFrame ports the private configuredActionFrame: the frame an
// action places a window at with the configured split, before gaps. Halves use
// the split ratio on their own axis, and corners use one on each axis. A
// trailing side takes the complement of the ratio. ok is false for any action
// that is not a half or a corner.
func coopConfiguredActionFrame(cfg coopGeometryConfig, action string, screen Rect) (Rect, bool) {
	h := cfg.Split.horizontal
	v := cfg.Split.vertical
	switch action {
	case "left-half":
		return coopHorizontalRect(screen, coopHalfLeading, h), true
	case "right-half":
		return coopHorizontalRect(screen, coopHalfTrailing, 1.0-h), true
	case "top-half":
		return coopVerticalRect(screen, coopHalfLeading, v), true
	case "bottom-half":
		return coopVerticalRect(screen, coopHalfTrailing, 1.0-v), true
	case "top-left":
		return coopCornerRect(screen, coopHalfLeading, coopHalfLeading, h, v), true
	case "top-right":
		return coopCornerRect(screen, coopHalfTrailing, coopHalfLeading, 1.0-h, v), true
	case "bottom-left":
		return coopCornerRect(screen, coopHalfLeading, coopHalfTrailing, h, 1.0-v), true
	case "bottom-right":
		return coopCornerRect(screen, coopHalfTrailing, coopHalfTrailing, 1.0-h, 1.0-v), true
	}
	return Rect{}, false
}

// coopRawCycleFrame ports the private rawCycleFrame. Halves cycle their own axis
// at the fraction, from the screen's edge. Corners use coopRawCornerCycleFrame.
// Upstream's 1/2 cycle entry is the even half, not the configured split, so a
// cycled half here is not the configured frame even at 1/2. ok is false for any
// other action.
func coopRawCycleFrame(cfg coopGeometryConfig, action string, fraction float64, screen Rect, axis int) (Rect, bool) {
	switch action {
	case "left-half":
		return coopHorizontalRect(screen, coopHalfLeading, fraction), true
	case "right-half":
		return coopHorizontalRect(screen, coopHalfTrailing, fraction), true
	case "top-half":
		return coopVerticalRect(screen, coopHalfLeading, fraction), true
	case "bottom-half":
		return coopVerticalRect(screen, coopHalfTrailing, fraction), true
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return coopRawCornerCycleFrame(cfg, action, fraction, screen, axis)
	}
	return Rect{}, false
}

// coopRawCornerCycleFrame ports the private rawCornerCycleFrame. The corner's
// cycled axis takes the fraction. The other axis keeps the corner's split share,
// taking the complement for a trailing side.
func coopRawCornerCycleFrame(cfg coopGeometryConfig, action string, fraction float64, screen Rect, axis int) (Rect, bool) {
	var horizontalSide, verticalSide coopHalfSplitSide
	switch action {
	case "top-left":
		horizontalSide, verticalSide = coopHalfLeading, coopHalfLeading
	case "top-right":
		horizontalSide, verticalSide = coopHalfTrailing, coopHalfLeading
	case "bottom-left":
		horizontalSide, verticalSide = coopHalfLeading, coopHalfTrailing
	case "bottom-right":
		horizontalSide, verticalSide = coopHalfTrailing, coopHalfTrailing
	default:
		return Rect{}, false
	}
	horizontalRatio := cfg.Split.horizontal
	verticalRatio := cfg.Split.vertical
	horizontalFraction := fraction
	if axis != cornerCycleExpansionHorizontal {
		horizontalFraction = coopSplitShare(horizontalRatio, horizontalSide)
	}
	verticalFraction := fraction
	if axis != cornerCycleExpansionVertical {
		verticalFraction = coopSplitShare(verticalRatio, verticalSide)
	}
	return coopCornerRect(screen, horizontalSide, verticalSide, horizontalFraction, verticalFraction), true
}

// coopSplitShare is the share of a split for a side: the ratio for the leading
// side and its complement for the trailing one. Upstream spells this out inline
// in both configured and cycle frames.
func coopSplitShare(ratio float64, side coopHalfSplitSide) float64 {
	if side == coopHalfTrailing {
		return 1.0 - ratio
	}
	return ratio
}

// coopSortedCycleFractions ports the private sortedCooperativeCycleSizes. The
// selection is already resolved and ordered in cfg, so this returns a copy of it.
func coopSortedCycleFractions(cfg coopGeometryConfig) []float64 {
	return append([]float64(nil), cfg.CycleFractions...)
}

// coopCycleTargetFrames ports the private cycleTargetFrames. Each selected cycle
// size yields one frame, in cycling order, with and without gaps. Actions that
// have no cycle frame yield none.
func coopCycleTargetFrames(cfg coopGeometryConfig, action string, screen Rect, axis int) []coopCycleTargetFrame {
	var frames []coopCycleTargetFrame
	for _, fraction := range coopSortedCycleFractions(cfg) {
		raw, ok := coopRawCycleFrame(cfg, action, fraction, screen, axis)
		if !ok {
			continue
		}
		frames = append(frames, coopCycleTargetFrame{
			fraction:    fraction,
			rawFrame:    raw,
			gappedFrame: coopGappedFrame(cfg, raw, action),
		})
	}
	return frames
}

// coopGapsApply reports whether upstream's WindowAction.gapsApplicable is not
// none for an action: every half and corner gets gaps in both dimensions.
func coopGapsApply(action string) bool {
	switch action {
	case "left-half", "right-half", "top-half", "bottom-half",
		"top-left", "top-right", "bottom-left", "bottom-right":
		return true
	}
	return false
}

// coopGapSharedEdges ports WindowAction.gapSharedEdge for the halves and corners.
// Each shared edge is the one that touches a neighbor. It receives half the gap,
// so two neighbors are separated by one full gap.
func coopGapSharedEdges(action string) gapEdges {
	switch action {
	case "left-half":
		return gapEdges{right: true}
	case "right-half":
		return gapEdges{left: true}
	case "top-half":
		return gapEdges{bottom: true}
	case "bottom-half":
		return gapEdges{top: true}
	case "top-left":
		return gapEdges{bottom: true, right: true}
	case "top-right":
		return gapEdges{bottom: true, left: true}
	case "bottom-left":
		return gapEdges{top: true, right: true}
	case "bottom-right":
		return gapEdges{top: true, left: true}
	}
	return gapEdges{}
}

// coopApplyGaps ports GapCalculation.applyGaps in y-up space, for both
// dimensions. The frame is inset by the full gap on every side. A shared edge
// then grows back by half a gap, moving its origin when the edge is the minimum
// (left or bottom). With skipTop, a top edge that is not shared is extended by a
// full gap, which runs it to the screen's top edge. Upstream has no minimum-size
// guard here, unlike applyWindowGaps in window_gaps.go.
func coopApplyGaps(frame Rect, shared gapEdges, gap float64, skipTop bool) Rect {
	half := gap / 2
	r := frame.insetBy(gap, gap)
	if shared.left {
		r.X -= half
		r.Width += half
	}
	if shared.right {
		r.Width += half
	}
	if shared.bottom {
		r.Y -= half
		r.Height += half
	}
	if shared.top {
		r.Height += half
	}
	if skipTop && !shared.top {
		r.Height += gap
	}
	return r
}

// coopGappedFrame ports the private gappedFrame: a frame with the configured gap
// applied when the action takes gaps and the gap is positive, otherwise the
// frame unchanged.
func coopGappedFrame(cfg coopGeometryConfig, frame Rect, action string) Rect {
	if !(cfg.GapSize > 0) || !coopGapsApply(action) {
		return frame
	}
	return coopApplyGaps(frame, coopGapSharedEdges(action), cfg.GapSize, cfg.SkipGapTopEdge)
}

// coopAdjacentCycleAction ports the private adjacentCycleAction: the action that
// places a neighbor on the far side of the moved edge, which is the one that
// shares a cooperative boundary. ok is false when the pair has no neighbor.
func coopAdjacentCycleAction(action string, movedEdge coopMovedEdge) (string, bool) {
	switch {
	case action == "left-half" && movedEdge == coopEdgeRight:
		return "right-half", true
	case action == "right-half" && movedEdge == coopEdgeLeft:
		return "left-half", true
	case action == "top-half" && movedEdge == coopEdgeBottom:
		return "bottom-half", true
	case action == "bottom-half" && movedEdge == coopEdgeTop:
		return "top-half", true
	case action == "top-left" && movedEdge == coopEdgeRight:
		return "top-right", true
	case action == "top-left" && movedEdge == coopEdgeBottom:
		return "bottom-left", true
	case action == "top-right" && movedEdge == coopEdgeLeft:
		return "top-left", true
	case action == "top-right" && movedEdge == coopEdgeBottom:
		return "bottom-right", true
	case action == "bottom-left" && movedEdge == coopEdgeRight:
		return "bottom-right", true
	case action == "bottom-left" && movedEdge == coopEdgeTop:
		return "top-left", true
	case action == "bottom-right" && movedEdge == coopEdgeLeft:
		return "bottom-left", true
	case action == "bottom-right" && movedEdge == coopEdgeTop:
		return "top-right", true
	}
	return "", false
}

// coopUniqueSortedSizes ports the private uniqueSortedSizes. The sizes are sorted
// ascending, and a size within 1/1000 of an earlier one is dropped.
func coopUniqueSortedSizes(sizes []float64) []float64 {
	sorted := append([]float64(nil), sizes...)
	sort.Float64s(sorted)
	var unique []float64
	for _, size := range sorted {
		duplicate := false
		for _, kept := range unique {
			if math.Abs(kept-size) <= 0.001 {
				duplicate = true
				break
			}
		}
		if !duplicate {
			unique = append(unique, size)
		}
	}
	return unique
}

// coopFrameAxisSize ports the private axisSize: the frame's width on the
// horizontal axis and its height otherwise. It reads the raw size, as upstream does.
func coopFrameAxisSize(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return frame.Width
	}
	return frame.Height
}

// coopAdjacentAxisSize ports the private adjacentAxisSize: how far a neighbor's
// far edge would extend from the focused window's moved edge, after the gap,
// clamped to zero.
func coopAdjacentAxisSize(cfg coopGeometryConfig, frame, focused Rect, movedEdge coopMovedEdge) float64 {
	gap := cfg.GapSize
	switch movedEdge {
	case coopEdgeRight:
		return math.Max(0, frame.stdMaxX()-(focused.stdMaxX()+gap))
	case coopEdgeLeft:
		return math.Max(0, (focused.stdMinX()-gap)-frame.stdMinX())
	case coopEdgeTop:
		return math.Max(0, frame.stdMaxY()-(focused.stdMaxY()+gap))
	default:
		return math.Max(0, (focused.stdMinY()-gap)-frame.stdMinY())
	}
}

// coopFramesMatch ports the private framesMatch: the frames agree within the
// tolerance on every edge and size.
func coopFramesMatch(lhs, rhs Rect, tolerance float64) bool {
	return !coopFramesDiffer(lhs, rhs, tolerance)
}

// coopFrameOccupiesSourceFor ports the private frame(_:occupiesSourceFor:). The
// frame must intersect the screen and sit on the screen edges that the action
// anchors to, either exactly or at its gap inset. A corner must meet both of its
// edges. Any other action never occupies a source.
func coopFrameOccupiesSourceFor(cfg coopGeometryConfig, frame Rect, action string, screen Rect, tolerance float64) bool {
	if frame.isNull() || !screen.intersects(frame) {
		return false
	}
	gap := cfg.GapSize
	switch action {
	case "left-half":
		return coopMatchesOuterMin(frame.stdMinX(), screen, cornerCycleExpansionHorizontal, tolerance, gap)
	case "right-half":
		return coopMatchesOuterMax(frame.stdMaxX(), screen, cornerCycleExpansionHorizontal, tolerance, gap)
	case "top-half":
		return coopMatchesOuterMax(frame.stdMaxY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "bottom-half":
		return coopMatchesOuterMin(frame.stdMinY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "top-left":
		return coopMatchesOuterMin(frame.stdMinX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMax(frame.stdMaxY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "top-right":
		return coopMatchesOuterMax(frame.stdMaxX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMax(frame.stdMaxY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "bottom-left":
		return coopMatchesOuterMin(frame.stdMinX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMin(frame.stdMinY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "bottom-right":
		return coopMatchesOuterMax(frame.stdMaxX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMin(frame.stdMinY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	}
	return false
}

// coopFrameResizedToSize ports the private frame(_:axis:movedEdge:size:). The
// moved edge is pulled to the given size along the axis, and the opposite edge
// stays fixed. The size is clamped to the screen's extent on that axis, with a
// negative size treated as zero.
func coopFrameResizedToSize(frame Rect, axis int, movedEdge coopMovedEdge, size float64, screen Rect) Rect {
	target := frame
	screenExtent := screen.Width
	if axis != cornerCycleExpansionHorizontal {
		screenExtent = screen.Height
	}
	bounded := math.Max(0, math.Min(size, screenExtent))
	switch movedEdge {
	case coopEdgeRight:
		target.Width = bounded
	case coopEdgeLeft:
		target.X = frame.stdMaxX() - bounded
		target.Width = bounded
	case coopEdgeTop:
		target.Height = bounded
	default:
		target.Y = frame.stdMaxY() - bounded
		target.Height = bounded
	}
	return target
}

// coopMovedEdgeMatches ports the private movedEdgeMatches. A horizontal axis
// belongs with the left and right edges, and a vertical axis with the top and bottom.
func coopMovedEdgeMatches(axis int, movedEdge coopMovedEdge) bool {
	if axis == cornerCycleExpansionHorizontal {
		return movedEdge == coopEdgeLeft || movedEdge == coopEdgeRight
	}
	return movedEdge == coopEdgeTop || movedEdge == coopEdgeBottom
}

// coopFrameIsAdjacentToCleanupSource ports the private frameIsAdjacentToCleanupSource.
// The frame must sit beyond the source's moved edge, with its perpendicular span
// matching the source's, and with a gap of cfg.GapSize between them.
func coopFrameIsAdjacentToCleanupSource(cfg coopGeometryConfig, frame, source Rect, movedEdge coopMovedEdge, axis int, tolerance float64) bool {
	if !coopMovedEdgeMatches(axis, movedEdge) || !coopMatchesPerpendicularSpan(frame, source, movedEdge, tolerance) {
		return false
	}
	gap := cfg.GapSize
	switch movedEdge {
	case coopEdgeRight:
		return math.Abs((frame.stdMinX()-source.stdMaxX())-gap) <= tolerance
	case coopEdgeLeft:
		return math.Abs((source.stdMinX()-frame.stdMaxX())-gap) <= tolerance
	case coopEdgeTop:
		return math.Abs((frame.stdMinY()-source.stdMaxY())-gap) <= tolerance
	default:
		return math.Abs((source.stdMinY()-frame.stdMaxY())-gap) <= tolerance
	}
}

// coopIntendedCleanupTargetFrames ports the private intendedCleanupTargetFrames.
// The configured frame, with gaps, comes first. The cycle frames follow, but
// only when the caller includes cycle targets and subsequent executions resize.
// Each frame is added once: a frame equal to one already listed (within 1/1000)
// is skipped, and so is a null frame.
func coopIntendedCleanupTargetFrames(cfg coopGeometryConfig, action string, screen Rect, axis int, includeCycleTargets bool) []Rect {
	var frames []Rect
	appendUnique := func(frame Rect) {
		if frame.isNull() {
			return
		}
		for _, kept := range frames {
			if !coopFramesDiffer(kept, frame, 0.001) {
				return
			}
		}
		frames = append(frames, frame)
	}

	if configured, ok := coopConfiguredActionFrame(cfg, action, screen); ok {
		appendUnique(coopGappedFrame(cfg, configured, action))
	}
	if !includeCycleTargets || !cfg.SubsequentResizes {
		return frames
	}
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		appendUnique(target.gappedFrame)
	}
	return frames
}

// coopNearestTargetSize ports the private nearestTargetSize. It returns the target
// size closest to the observed size, and false when that size is within the
// tolerance of the observed one. On a tie the earlier frame wins, as Swift's
// min(by:) does.
func coopNearestTargetSize(observedSize float64, frames []Rect, axis int, tolerance float64) (float64, bool) {
	if len(frames) == 0 {
		return 0, false
	}
	target := coopFrameAxisSize(frames[0], axis)
	for _, frame := range frames[1:] {
		size := coopFrameAxisSize(frame, axis)
		if math.Abs(size-observedSize) < math.Abs(target-observedSize) {
			target = size
		}
	}
	if !(math.Abs(target-observedSize) > tolerance) {
		return 0, false
	}
	return target, true
}

// coopObservedFrameMatchesNonConfiguredCycleTarget ports the private function of
// the same name. The observed size matches a cycle size that differs from the
// configured size.
func coopObservedFrameMatchesNonConfiguredCycleTarget(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, configuredSize, tolerance float64) bool {
	observedSize := coopFrameAxisSize(observed, axis)
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		targetSize := coopFrameAxisSize(target.gappedFrame, axis)
		if math.Abs(targetSize-observedSize) <= tolerance && math.Abs(targetSize-configuredSize) > tolerance {
			return true
		}
	}
	return false
}

// coopObservedFrameMatchesCycleTarget ports the private function of the same name.
// The observed size matches any cycle size.
func coopObservedFrameMatchesCycleTarget(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, tolerance float64) bool {
	observedSize := coopFrameAxisSize(observed, axis)
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		if math.Abs(coopFrameAxisSize(target.gappedFrame, axis)-observedSize) <= tolerance {
			return true
		}
	}
	return false
}

// coopAdjacentSmallerCycleTargetContainsWindow ports the private function of the
// same name. A neighbor on the moved edge is narrower than the configured size
// and matches a cycle size of the adjacent action, which means the observed
// window is not a cleanup source: the neighbor already occupies the space.
func coopAdjacentSmallerCycleTargetContainsWindow(cfg coopGeometryConfig, candidates []coopCandidate, observed Rect, action string, screen Rect, axis int, movedEdge coopMovedEdge, configuredSize, tolerance float64) bool {
	adjacentAction, ok := coopAdjacentCycleAction(action, movedEdge)
	if !ok {
		return false
	}
	var adjacentSizes []float64
	for _, target := range coopCycleTargetFrames(cfg, adjacentAction, screen, axis) {
		adjacentSizes = append(adjacentSizes, coopFrameAxisSize(target.gappedFrame, axis))
	}
	sizeTolerance := math.Max(4, tolerance)

	for _, candidate := range candidates {
		frame := candidate.Frame
		if !coopFrameIsAdjacentToCleanupSource(cfg, frame, observed, movedEdge, axis, tolerance) {
			continue
		}
		currentSize := coopFrameAxisSize(frame, axis)
		if !(currentSize < configuredSize-sizeTolerance) {
			continue
		}
		for _, adjacentSize := range adjacentSizes {
			if math.Abs(adjacentSize-currentSize) <= sizeTolerance {
				return true
			}
		}
	}
	return false
}

// coopCycleLookAheadTargetForMinimumRestrictedAdjacent ports the function of the
// same name. A neighbor between the smallest and second-smallest cycle sizes is
// often already minimum-constrained. Expanding into that band would spend a
// repeat as a no-op, so the target skips ahead to the next cycle size that
// differs from the old frame.
func coopCycleLookAheadTargetForMinimumRestrictedAdjacent(cfg coopGeometryConfig, action string, oldFocused, requested, screen Rect, candidates []coopCandidate, axis int, movedEdge coopMovedEdge, tolerance float64) (coopCycleLookAheadTarget, bool) {
	if !coopFocusedWindowIsExpanding(oldFocused, requested, axis) {
		return coopCycleLookAheadTarget{}, false
	}
	adjacentAction, ok := coopAdjacentCycleAction(action, movedEdge)
	if !ok {
		return coopCycleLookAheadTarget{}, false
	}

	targetFrames := coopCycleTargetFrames(cfg, action, screen, axis)
	if len(targetFrames) <= 1 {
		return coopCycleLookAheadTarget{}, false
	}
	requestedIndex := -1
	for i, target := range targetFrames {
		if coopFramesMatch(target.gappedFrame, requested, 1) {
			requestedIndex = i
			break
		}
	}
	if requestedIndex < 0 {
		return coopCycleLookAheadTarget{}, false
	}

	var adjacentSizes []float64
	for _, target := range coopCycleTargetFrames(cfg, adjacentAction, screen, axis) {
		adjacentSizes = append(adjacentSizes, coopFrameAxisSize(target.gappedFrame, axis))
	}
	adjacentSizes = coopUniqueSortedSizes(adjacentSizes)
	if len(adjacentSizes) < 2 {
		return coopCycleLookAheadTarget{}, false
	}
	minimumCycleSize := adjacentSizes[0]
	secondMinimumCycleSize := adjacentSizes[1]
	sizeTolerance := math.Max(4, tolerance)
	// Detection tolerance finds neighbors; only a fixed 4 points decides that a
	// size sits on a cycle boundary.
	const cycleBoundaryTolerance = 4.0

	var restrictedAdjacent *coopCandidate
	for i := range candidates {
		candidate := candidates[i]
		frame := candidate.Frame
		if !coopFrameIsAdjacentToCleanupSource(cfg, frame, oldFocused, movedEdge, axis, tolerance) {
			continue
		}
		currentSize := coopFrameAxisSize(frame, axis)
		proposedSize := coopAdjacentAxisSize(cfg, frame, requested, movedEdge)
		if currentSize > minimumCycleSize+cycleBoundaryTolerance &&
			currentSize < secondMinimumCycleSize-cycleBoundaryTolerance &&
			proposedSize < currentSize-sizeTolerance {
			restrictedAdjacent = &candidate
			break
		}
	}
	if restrictedAdjacent == nil {
		return coopCycleLookAheadTarget{}, false
	}

	nextIndex := (requestedIndex + 1) % len(targetFrames)
	for range targetFrames {
		target := targetFrames[nextIndex]
		if !coopFramesMatch(target.gappedFrame, oldFocused, sizeTolerance) {
			return coopCycleLookAheadTarget{
				rawFrame:             target.rawFrame,
				gappedFrame:          target.gappedFrame,
				skippedFraction:      targetFrames[requestedIndex].fraction,
				targetFraction:       target.fraction,
				restrictedAdjacentID: restrictedAdjacent.ID,
			}, true
		}
		nextIndex = (nextIndex + 1) % len(targetFrames)
	}
	return coopCycleLookAheadTarget{}, false
}

// coopMinimumRestrictedCleanupTargetFrame ports the private function of the same
// name. An observed size strictly between the smallest and second-smallest cycle
// sizes (each shifted 4 points inward) is taken to be pinned at the smallest one.
// The frame returned is resized to that smallest size on the moved edge.
func coopMinimumRestrictedCleanupTargetFrame(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64) (Rect, bool) {
	var sizes []float64
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		sizes = append(sizes, coopFrameAxisSize(target.gappedFrame, axis))
	}
	sizes = coopUniqueSortedSizes(sizes)
	if len(sizes) < 2 {
		return Rect{}, false
	}
	minimumCycleSize := sizes[0]
	secondMinimumCycleSize := sizes[1]
	observedSize := coopFrameAxisSize(observed, axis)
	// Keep a near-boundary constrained size distinct from the exact cycle size it could not reach.
	const cycleBoundaryTolerance = 4.0

	if !(observedSize > minimumCycleSize+cycleBoundaryTolerance && observedSize < secondMinimumCycleSize-cycleBoundaryTolerance) {
		return Rect{}, false
	}
	return coopFrameResizedToSize(observed, axis, movedEdge, minimumCycleSize, screen), true
}

// coopCleanupSourceFrame ports cleanupSourceFrame. It returns the source frame a
// departing cooperative window leaves behind: the observed source window if one
// is found, otherwise the old focused frame when the action is a corner pinned at
// its minimum.
func coopCleanupSourceFrame(cfg coopGeometryConfig, action string, oldFocused Rect, candidates []coopCandidate, screen Rect, axis int, movedEdge coopMovedEdge, tolerance, captureTolerance float64) (Rect, bool) {
	if frame, ok := coopObservedCooperativeSourceFrame(cfg, action, oldFocused, candidates, screen, axis, movedEdge, tolerance, captureTolerance); ok {
		return frame, true
	}
	return coopDepartedMinimumRestrictedCleanupSourceFrame(cfg, action, oldFocused, screen, axis, movedEdge, tolerance)
}

// coopObservedCooperativeSourceFrame ports the function of the same name. A
// candidate qualifies when its size on the axis matches the old focused frame
// within the detection or capture tolerance, and it occupies the source of the
// action. A half must also share the old frame's perpendicular span, while a
// corner need not. Among the qualifying candidates, the largest wins. Ties go to
// the lowest window id, as upstream's comparator decides.
func coopObservedCooperativeSourceFrame(cfg coopGeometryConfig, action string, oldFocused Rect, candidates []coopCandidate, screen Rect, axis int, movedEdge coopMovedEdge, tolerance, captureTolerance float64) (Rect, bool) {
	sizeTolerance := math.Max(tolerance, captureTolerance)
	var sourceCandidates []coopCandidate
	for _, candidate := range candidates {
		frame := candidate.Frame
		if !(math.Abs(coopFrameAxisSize(frame, axis)-coopFrameAxisSize(oldFocused, axis)) <= sizeTolerance) {
			continue
		}
		if !coopFrameOccupiesSourceFor(cfg, frame, action, screen, tolerance) {
			continue
		}
		if coopIsCornerAction(action) || coopMatchesPerpendicularSpan(frame, oldFocused, movedEdge, sizeTolerance) {
			sourceCandidates = append(sourceCandidates, candidate)
		}
	}
	if len(sourceCandidates) == 0 {
		return Rect{}, false
	}

	// Swift's max(by:): the result is replaced only by a strictly greater element.
	best := sourceCandidates[0]
	for _, candidate := range sourceCandidates[1:] {
		if coopSourceCandidateLess(best, candidate, axis, tolerance) {
			best = candidate
		}
	}
	return best.Frame, true
}

// coopSourceCandidateLess is the strict ordering of the source candidates:
// smaller on the axis is less, and an equal size puts the higher id first.
func coopSourceCandidateLess(lhs, rhs coopCandidate, axis int, tolerance float64) bool {
	lhsSize := coopFrameAxisSize(lhs.Frame, axis)
	rhsSize := coopFrameAxisSize(rhs.Frame, axis)
	if math.Abs(lhsSize-rhsSize) > tolerance {
		return lhsSize < rhsSize
	}
	return lhs.ID > rhs.ID
}

// coopDepartedMinimumRestrictedCleanupSourceFrame ports the function of the same
// name. A corner whose old frame is pinned at its minimum still counts as a
// source, so the old frame itself is returned.
func coopDepartedMinimumRestrictedCleanupSourceFrame(cfg coopGeometryConfig, action string, oldFocused Rect, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64) (Rect, bool) {
	if !coopIsCornerAction(action) {
		return Rect{}, false
	}
	if _, ok := coopMinimumRestrictedCleanupTargetFrame(cfg, action, oldFocused, screen, axis, movedEdge, tolerance); !ok {
		return Rect{}, false
	}
	return oldFocused, true
}

// coopCleanupTargetFrame ports the function of the same name. It returns the frame
// that a cleanup should leave on the source window, or false when nothing needs
// changing. The observed window is matched first against the configured frame,
// then against the cycle sizes, and then against the minimum-restricted size.
func coopCleanupTargetFrame(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64, includeCycleTargets bool, candidates []coopCandidate) (Rect, bool) {
	observedSize := coopFrameAxisSize(observed, axis)
	targetFrames := coopIntendedCleanupTargetFrames(cfg, action, screen, axis, includeCycleTargets)
	if configured, ok := coopConfiguredActionFrame(cfg, action, screen); ok {
		configuredSize := coopFrameAxisSize(coopGappedFrame(cfg, configured, action), axis)
		if observedSize > configuredSize+tolerance {
			if coopObservedFrameMatchesNonConfiguredCycleTarget(cfg, action, observed, screen, axis, configuredSize, tolerance) {
				return Rect{}, false
			}
			if coopAdjacentSmallerCycleTargetContainsWindow(cfg, candidates, observed, action, screen, axis, movedEdge, configuredSize, tolerance) {
				return Rect{}, false
			}
			if targetSize, ok := coopNearestTargetSize(observedSize, targetFrames, axis, tolerance); ok {
				return coopFrameResizedToSize(observed, axis, movedEdge, targetSize, screen), true
			}
		}
	}

	if includeCycleTargets && coopObservedFrameMatchesCycleTarget(cfg, action, observed, screen, axis, tolerance) {
		return Rect{}, false
	}
	return coopMinimumRestrictedCleanupTargetFrame(cfg, action, observed, screen, axis, movedEdge, tolerance)
}

// coopCleanupDestinationAllowsSourceResize ports the function of the same name. A
// source may shrink when its destination is adjacent to it. Otherwise the
// destination must match the source's minimum-restricted target.
func coopCleanupDestinationAllowsSourceResize(cfg coopGeometryConfig, action string, observed, target, focusedDestination Rect, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64) bool {
	if coopFrameIsAdjacentToCleanupSource(cfg, focusedDestination, observed, movedEdge, axis, tolerance) {
		return true
	}
	minimumRestrictedTarget, ok := coopMinimumRestrictedCleanupTargetFrame(cfg, action, observed, screen, axis, movedEdge, tolerance)
	if !ok {
		return false
	}
	return coopFramesMatch(minimumRestrictedTarget, target, math.Max(4, tolerance))
}
