package coop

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
// action_frames.go, the cycle matching in cycle_targets.go
// and the cleanup selection in cleanup_geometry.go.
//
// Coordinate space: as in resize_plan.go, every frame here is in
// upstream's y-up Cocoa space (bottom-left origin, y growing upward). The
// "top" edge of a frame is therefore its maxY and the "bottom" edge its minY.
// The Go repo's placements are top-left; Flip converts a frame between the
// two spaces. Nothing in this file flips a frame on its own.
//
// Actions are named as in split_ratio.go ("left-half", "top-left", and so on).
// Upstream's WindowAction cases map one to one onto those names; any other name
// gives the zero answer that upstream's default branch gives.
//
// Configuration: upstream reads Defaults and ActiveSideSplitRatios inside each
// function. Here they arrive in GeometryConfig. Every function that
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

// side is the private Side of the coordinator: the screen edge an action
// anchors to. A corner anchors to two sides; axis selects which one counts as its
// moved side (see sideFor).
type side int

const (
	sideLeft side = iota
	sideRight
	sideTop
	sideBottom
)

// Source maps upstream's ExecutionSource onto the entry points of this repo.
// Upstream allows a cooperative resize only from a keyboard shortcut and from
// drag-to-snap. The other sources do not resize. One-shot CLI commands take none
// of these: they place through performOneShotPlacement, which has no window
// source and no history, so they never reach the coordinator.
type Source int

const (
	// SourceKeyboardShortcut is a listener hotkey (shortcuts.go) or a mouse
	// button shortcut (mouse_button.go), as upstream's are. Allowed.
	SourceKeyboardShortcut Source = iota
	// SourceMenuItem is a menu bar item (menu_actions.go). Not allowed.
	SourceMenuItem
	// SourceURL is a rectangle:// URL the listener received (url_action.go).
	// Not allowed.
	SourceURL
	// SourceDragToSnap is a drag-to-snap placement (snap_drag.go). Allowed.
	SourceDragToSnap
	// SourceTitleBar is a title bar double-click or drag (title_bar.go) or a
	// green button click (green_button.go). Not allowed.
	SourceTitleBar
	// SourceNewWindow is a new-window placement (new_window.go). Not allowed.
	SourceNewWindow
)

// halfSplitSide is upstream's HalfSplitSide. Leading is the left side of a
// horizontal split and the top side of a vertical split; trailing is the right
// and bottom sides.
type halfSplitSide int

const (
	halfLeading halfSplitSide = iota
	halfTrailing
)

// GeometryConfig holds the settings that upstream reads from Defaults and
// ActiveSideSplitRatios while computing the frames in this file.
type GeometryConfig struct {
	// Split is the leading-side fraction of the horizontal and vertical splits for
	// the screen the frames are on. Upstream asks ActiveSideSplitRatios per screen,
	// so a caller passes the split of the screen it is computing for.
	Split Split
	// CycleFractions are the selected cycle sizes as fractions, in cycling order
	// (CycleSize.sortedSelectedSizes). Callers resolve Defaults.cycleSizesIsChanged
	// themselves, with cycleSizeFractions for a selection and the default bits
	// (1/2, 2/3 and 1/3) otherwise.
	CycleFractions []float64
	// CornerAxis is Defaults.cornerCycleExpansionAxis, a corner expansion mode:
	// ExpansionHorizontal, ExpansionVertical or
	// ExpansionDisplayOrientation. AxisFor resolves it per screen.
	CornerAxis int
	// GapSize is max(0, Defaults.gapSize).
	GapSize float64
	// SkipGapTopEdge is Defaults.skipGapTopEdge.
	SkipGapTopEdge bool
	// SubsequentResizes is Defaults.subsequentExecutionMode.resizes. It gates
	// whether the cycle sizes count as intended cleanup targets.
	SubsequentResizes bool
}

// cycleTargetFrame is upstream's private CooperativeCycleTargetFrame. The
// cycle size is identified by its fraction, which is unique within a selection.
type cycleTargetFrame struct {
	fraction    float64
	rawFrame    Rect
	gappedFrame Rect
}

// CycleLookAheadTarget is CooperativeCycleLookAheadTarget. The skipped and
// target sizes are cycle fractions, as in cycleTargetFrame.
type CycleLookAheadTarget struct {
	RawFrame             Rect
	GappedFrame          Rect
	SkippedFraction      float64
	TargetFraction       float64
	RestrictedAdjacentID uint32
}

// AxisFor ports CooperativeResizeCoordinator.axis(for:screenFrame:). Corners
// use the configured corner expansion mode resolved for screen, left and right
// halves are horizontal, top and bottom halves are vertical. ok is false for
// every other action.
func AxisFor(action string, cfg GeometryConfig, screen Rect) (axis int, ok bool) {
	switch action {
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return CornerCycleAxisFor(cfg.CornerAxis, screen), true
	case "left-half", "right-half":
		return ExpansionHorizontal, true
	case "top-half", "bottom-half":
		return ExpansionVertical, true
	}
	return 0, false
}

// sideFor ports the private CooperativeResizeCoordinator.side(for:cornerAxis:).
// A corner anchors to its horizontal side when cornerAxis, the resolved corner
// expansion axis, is horizontal, and to its vertical side otherwise. ok is false
// for every other action.
func sideFor(action string, cornerAxis int) (side side, ok bool) {
	horizontal := cornerAxis == ExpansionHorizontal
	switch action {
	case "left-half":
		return sideLeft, true
	case "right-half":
		return sideRight, true
	case "top-half":
		return sideTop, true
	case "bottom-half":
		return sideBottom, true
	case "top-left":
		if horizontal {
			return sideLeft, true
		}
		return sideTop, true
	case "top-right":
		if horizontal {
			return sideRight, true
		}
		return sideTop, true
	case "bottom-left":
		if horizontal {
			return sideLeft, true
		}
		return sideBottom, true
	case "bottom-right":
		if horizontal {
			return sideRight, true
		}
		return sideBottom, true
	}
	return 0, false
}

// MovedEdgeFor ports CooperativeResizeCoordinator.movedEdge(for:axis:): the
// edge of the focused window that moves is the one opposite its anchored side.
// axis is the action's axis from AxisFor. ok is false for every action
// without a side.
func MovedEdgeFor(action string, axis int) (MovedEdge, bool) {
	side, ok := sideFor(action, axis)
	if !ok {
		return 0, false
	}
	switch side {
	case sideLeft:
		return edgeRight, true
	case sideRight:
		return edgeLeft, true
	case sideTop:
		return edgeBottom, true
	default:
		return edgeTop, true
	}
}

// IsCornerAction ports CooperativeResizeCoordinator.isCornerAction.
func IsCornerAction(action string) bool {
	switch action {
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return true
	}
	return false
}

// AllowsResize ports CooperativeResizeCoordinator.allowsResize(from:). Only
// the keyboard shortcut and drag-to-snap sources resize cooperatively.
func AllowsResize(source Source) bool {
	switch source {
	case SourceKeyboardShortcut, SourceDragToSnap:
		return true
	}
	return false
}
