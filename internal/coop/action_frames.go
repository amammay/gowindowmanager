package coop

import "math"

// The configured and cycle frames of the half and corner actions, with their gaps,
// in the y-up space of geometry.go.

// Flip converts a frame between this repo's top-left space and upstream's
// y-up space. primaryTop is the y-up coordinate of the top edge of the primary
// display, which is its height when the primary display's origin is zero. The
// conversion is its own inverse. In y-up the frame's top is minY+height, so the
// new origin is primaryTop minus the old top.
func Flip(r Rect, primaryTop float64) Rect {
	return r.FlipY(primaryTop)
}

// floorDimension ports HalfSplitFrameCalculation.floorDimension, which
// floors after adding a 1/10000 tolerance so that binary rounding does not drop a
// point.
func floorDimension(value float64) float64 {
	return math.Floor(value + 0.0001)
}

// horizontalRect ports HalfSplitFrameCalculation.horizontalRect: a column of
// the screen's full height, with its width the floored fraction of the screen's
// width. The leading column sits on the left and the trailing one on the right.
func horizontalRect(screen Rect, side halfSplitSide, fraction float64) Rect {
	r := screen
	r.Width = floorDimension(screen.Width * fraction)
	if side == halfTrailing {
		r.X = screen.MaxX() - r.Width
	}
	return r
}

// verticalRect ports HalfSplitFrameCalculation.verticalRect in y-up space: a
// row of the screen's full width, with its height the floored fraction of the
// screen's height. The leading row sits at the top (its origin is maxY minus the
// height) and the trailing row at the bottom.
func verticalRect(screen Rect, side halfSplitSide, fraction float64) Rect {
	r := screen
	r.Height = floorDimension(screen.Height * fraction)
	if side == halfLeading {
		r.Y = screen.MaxY() - r.Height
	}
	return r
}

// cornerRect ports HalfSplitFrameCalculation.cornerRect: the x extent comes
// from the horizontal split and the y extent from the vertical split.
func cornerRect(screen Rect, horizontalSide, verticalSide halfSplitSide, horizontalFraction, verticalFraction float64) Rect {
	h := horizontalRect(screen, horizontalSide, horizontalFraction)
	v := verticalRect(screen, verticalSide, verticalFraction)
	r := screen
	r.X, r.Width = h.X, h.Width
	r.Y, r.Height = v.Y, v.Height
	return r
}

// ConfiguredActionFrame ports the private ConfiguredActionFrame: the frame an
// action places a window at with the configured split, before gaps. Halves use
// the split ratio on their own axis, and corners use one on each axis. A
// trailing side takes the complement of the ratio. ok is false for any action
// that is not a half or a corner.
func ConfiguredActionFrame(cfg GeometryConfig, action string, screen Rect) (Rect, bool) {
	h := cfg.Split.Horizontal
	v := cfg.Split.Vertical
	switch action {
	case "left-half":
		return horizontalRect(screen, halfLeading, h), true
	case "right-half":
		return horizontalRect(screen, halfTrailing, 1.0-h), true
	case "top-half":
		return verticalRect(screen, halfLeading, v), true
	case "bottom-half":
		return verticalRect(screen, halfTrailing, 1.0-v), true
	case "top-left":
		return cornerRect(screen, halfLeading, halfLeading, h, v), true
	case "top-right":
		return cornerRect(screen, halfTrailing, halfLeading, 1.0-h, v), true
	case "bottom-left":
		return cornerRect(screen, halfLeading, halfTrailing, h, 1.0-v), true
	case "bottom-right":
		return cornerRect(screen, halfTrailing, halfTrailing, 1.0-h, 1.0-v), true
	}
	return Rect{}, false
}

// rawCycleFrame ports the private rawCycleFrame. Halves cycle their own axis
// at the fraction, from the screen's edge. Corners use rawCornerCycleFrame.
// Upstream's 1/2 cycle entry is the even half, not the configured split, so a
// cycled half here is not the configured frame even at 1/2. ok is false for any
// other action.
func rawCycleFrame(cfg GeometryConfig, action string, fraction float64, screen Rect, axis int) (Rect, bool) {
	switch action {
	case "left-half":
		return horizontalRect(screen, halfLeading, fraction), true
	case "right-half":
		return horizontalRect(screen, halfTrailing, fraction), true
	case "top-half":
		return verticalRect(screen, halfLeading, fraction), true
	case "bottom-half":
		return verticalRect(screen, halfTrailing, fraction), true
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return rawCornerCycleFrame(cfg, action, fraction, screen, axis)
	}
	return Rect{}, false
}

// rawCornerCycleFrame ports the private rawCornerCycleFrame. The corner's
// cycled axis takes the fraction. The other axis keeps the corner's split share,
// taking the complement for a trailing side.
func rawCornerCycleFrame(cfg GeometryConfig, action string, fraction float64, screen Rect, axis int) (Rect, bool) {
	var horizontalSide, verticalSide halfSplitSide
	switch action {
	case "top-left":
		horizontalSide, verticalSide = halfLeading, halfLeading
	case "top-right":
		horizontalSide, verticalSide = halfTrailing, halfLeading
	case "bottom-left":
		horizontalSide, verticalSide = halfLeading, halfTrailing
	case "bottom-right":
		horizontalSide, verticalSide = halfTrailing, halfTrailing
	default:
		return Rect{}, false
	}
	horizontalRatio := cfg.Split.Horizontal
	verticalRatio := cfg.Split.Vertical
	horizontalFraction := fraction
	if axis != ExpansionHorizontal {
		horizontalFraction = splitShare(horizontalRatio, horizontalSide)
	}
	verticalFraction := fraction
	if axis != ExpansionVertical {
		verticalFraction = splitShare(verticalRatio, verticalSide)
	}
	return cornerRect(screen, horizontalSide, verticalSide, horizontalFraction, verticalFraction), true
}

// splitShare is the share of a split for a side: the ratio for the leading
// side and its complement for the trailing one. Upstream spells this out inline
// in both configured and cycle frames.
func splitShare(ratio float64, side halfSplitSide) float64 {
	if side == halfTrailing {
		return 1.0 - ratio
	}
	return ratio
}

// sortedCycleFractions ports the private sortedCooperativeCycleSizes. The
// selection is already resolved and ordered in cfg, so this returns a copy of it.
func sortedCycleFractions(cfg GeometryConfig) []float64 {
	return append([]float64(nil), cfg.CycleFractions...)
}

// cycleTargetFrames ports the private cycleTargetFrames. Each selected cycle
// size yields one frame, in cycling order, with and without gaps. Actions that
// have no cycle frame yield none.
func cycleTargetFrames(cfg GeometryConfig, action string, screen Rect, axis int) []cycleTargetFrame {
	var frames []cycleTargetFrame
	for _, fraction := range sortedCycleFractions(cfg) {
		raw, ok := rawCycleFrame(cfg, action, fraction, screen, axis)
		if !ok {
			continue
		}
		frames = append(frames, cycleTargetFrame{
			fraction:    fraction,
			rawFrame:    raw,
			gappedFrame: gappedFrame(cfg, raw, action),
		})
	}
	return frames
}

// gapsApply reports whether upstream's WindowAction.gapsApplicable is not
// none for an action: every half and corner gets gaps in both dimensions.
func gapsApply(action string) bool {
	switch action {
	case "left-half", "right-half", "top-half", "bottom-half",
		"top-left", "top-right", "bottom-left", "bottom-right":
		return true
	}
	return false
}

// gapSharedEdges ports WindowAction.gapSharedEdge for the halves and corners.
// Each shared edge is the one that touches a neighbor. It receives half the gap,
// so two neighbors are separated by one full gap.
func gapSharedEdges(action string) GapEdges {
	switch action {
	case "left-half":
		return GapEdges{Right: true}
	case "right-half":
		return GapEdges{Left: true}
	case "top-half":
		return GapEdges{Bottom: true}
	case "bottom-half":
		return GapEdges{Top: true}
	case "top-left":
		return GapEdges{Bottom: true, Right: true}
	case "top-right":
		return GapEdges{Bottom: true, Left: true}
	case "bottom-left":
		return GapEdges{Top: true, Right: true}
	case "bottom-right":
		return GapEdges{Top: true, Left: true}
	}
	return GapEdges{}
}

// applyGaps ports GapCalculation.applyGaps in y-up space, for both
// dimensions. The frame is inset by the full gap on every side. A shared edge
// then grows back by half a gap, moving its origin when the edge is the minimum
// (left or bottom). With skipTop, a top edge that is not shared is extended by a
// full gap, which runs it to the screen's top edge. Upstream has no minimum-size
// guard here, unlike applyWindowGaps in window_gaps.go.
func applyGaps(frame Rect, shared GapEdges, gap float64, skipTop bool) Rect {
	half := gap / 2
	r := frame.InsetBy(gap, gap)
	if shared.Left {
		r.X -= half
		r.Width += half
	}
	if shared.Right {
		r.Width += half
	}
	if shared.Bottom {
		r.Y -= half
		r.Height += half
	}
	if shared.Top {
		r.Height += half
	}
	if skipTop && !shared.Top {
		r.Height += gap
	}
	return r
}

// gappedFrame ports the private gappedFrame: a frame with the configured gap
// applied when the action takes gaps and the gap is positive, otherwise the
// frame unchanged.
func gappedFrame(cfg GeometryConfig, frame Rect, action string) Rect {
	if !(cfg.GapSize > 0) || !gapsApply(action) {
		return frame
	}
	return applyGaps(frame, gapSharedEdges(action), cfg.GapSize, cfg.SkipGapTopEdge)
}
