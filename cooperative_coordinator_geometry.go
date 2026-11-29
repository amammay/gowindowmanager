package main

// This file is a pure port of the geometry half of upstream Rectangle's
// CooperativeCornerResize/CooperativeResizeCoordinator.swift: the statics that
// classify an action (axis, moved edge, side, corner, and whether a source may
// resize), the configured and cycle frames of the halves and corners, and the
// cleanup source and target selection that decides which window a departing
// cooperative window leaves behind. The runtime half of the coordinator (finding
// live windows, writing frames, history, and settling after refused writes) is in
// cooperative_coordinator.go, and nothing in this half touches a window.
//
// This file holds the shared types and the action statics. The frames are in
// cooperative_action_frames.go, the cycle matching in cooperative_cycle_targets.go
// and the cleanup selection in cooperative_cleanup_geometry.go.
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
