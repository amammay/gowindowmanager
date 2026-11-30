package main

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The configured and cycle frames of the half and corner actions, with their gaps,
// in the y-up space of cooperative_coordinator_geometry.go.

// coopFlip converts a frame between this repo's top-left space and upstream's
// y-up space. primaryTop is the y-up coordinate of the top edge of the primary
// display, which is its height when the primary display's origin is zero. The
// conversion is its own inverse. In y-up the frame's top is minY+height, so the
// new origin is primaryTop minus the old top.
func coopFlip(r Rect, primaryTop float64) Rect {
	return Rect(geometry.Rect(r).FlipY(primaryTop))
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
