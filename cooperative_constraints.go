package main

import (
	"fmt"
	"math"
)

// Constraint solving: the legal interval of the shared edge and the minimum sizes
// that bound it.

// coopEdgeRange is CooperativeCornerResize.EdgeRange: the legal interval for
// the shared edge, with the reasons that set each bound.
type coopEdgeRange struct {
	min, max     float64
	lowerReasons []string
	upperReasons []string
}

// requireMin ports EdgeRange.requireMin.
func (e *coopEdgeRange) requireMin(value float64, reason string) {
	if value > e.min+0.001 {
		e.min = value
		e.lowerReasons = []string{reason}
	} else if math.Abs(value-e.min) <= 0.001 {
		e.lowerReasons = append(e.lowerReasons, reason)
	}
}

// requireMax ports EdgeRange.requireMax.
func (e *coopEdgeRange) requireMax(value float64, reason string) {
	if value < e.max-0.001 {
		e.max = value
		e.upperReasons = []string{reason}
	} else if math.Abs(value-e.max) <= 0.001 {
		e.upperReasons = append(e.upperReasons, reason)
	}
}

// coopConstrainSameSideWindow ports CooperativeCornerResize.constrainSameSideWindow.
// The window keeps its minimum size on the side that stays fixed.
func coopConstrainSameSideWindow(edgeRange *coopEdgeRange, label string, movedEdge coopMovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, minimumSize coopSize) {
	minimumAxisSize := coopAxisSize(minimumSize, axis)
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		fixedMin := coopClamp(coopAxisMin(newFocusedFrame, axis), coopAxisMin(screenFrame, axis), coopAxisMax(screenFrame, axis))
		edgeRange.requireMin(fixedMin+minimumAxisSize, fmt.Sprintf("%s minimum %s", label, coopAxisSizeName(axis)))
	default:
		fixedMax := coopClamp(coopAxisMax(newFocusedFrame, axis), coopAxisMin(screenFrame, axis), coopAxisMax(screenFrame, axis))
		edgeRange.requireMax(fixedMax-minimumAxisSize, fmt.Sprintf("%s minimum %s", label, coopAxisSizeName(axis)))
	}
}

// coopConstrainAdjacentWindow ports CooperativeCornerResize.constrainAdjacentWindow.
// The adjacent window keeps its minimum size inside the visible frame, past the gap.
func coopConstrainAdjacentWindow(edgeRange *coopEdgeRange, label string, movedEdge coopMovedEdge,
	axis int, candidateFrame, screenFrame Rect, minimumSize coopSize, gapSize float64) {
	minimumAxisSize := coopAxisSize(minimumSize, axis)
	reason := fmt.Sprintf("%s minimum %s inside visible frame with gap", label, coopAxisSizeName(axis))
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		outerMax := math.Min(coopAxisMax(candidateFrame, axis), coopAxisMax(screenFrame, axis))
		edgeRange.requireMax(outerMax-gapSize-minimumAxisSize, reason)
	default:
		outerMin := math.Max(coopAxisMin(candidateFrame, axis), coopAxisMin(screenFrame, axis))
		edgeRange.requireMin(outerMin+gapSize+minimumAxisSize, reason)
	}
}

// coopConstrainAffectedWindow ports CooperativeCornerResize.constrainAffectedWindow.
func coopConstrainAffectedWindow(edgeRange *coopEdgeRange, aw coopAffectedWindow, movedEdge coopMovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) {
	label := fmt.Sprintf("window %d", aw.candidate.ID)
	switch aw.role {
	case coopRoleMatchingFocusedFrame, coopRoleMatchingMovingSpan:
		coopConstrainSameSideWindow(edgeRange, label, movedEdge, axis, newFocusedFrame, screenFrame, aw.minimumSize)
	case coopRoleAdjacent:
		coopConstrainAdjacentWindow(edgeRange, label, movedEdge, axis, aw.layoutFrame, screenFrame,
			aw.minimumSize, gapSize)
	}
}

// coopReductionReasons ports CooperativeCornerResize.reductionReasons.
func coopReductionReasons(desiredEdge float64, edgeRange coopEdgeRange) []string {
	if edgeRange.min > edgeRange.max {
		combined := append(append([]string{}, edgeRange.lowerReasons...), edgeRange.upperReasons...)
		if len(combined) == 0 {
			return []string{"no legal shared-edge position satisfies all constraints"}
		}
		return combined
	}
	if desiredEdge < edgeRange.min {
		if len(edgeRange.lowerReasons) == 0 {
			return []string{"visible frame lower bound"}
		}
		return edgeRange.lowerReasons
	}
	if desiredEdge > edgeRange.max {
		if len(edgeRange.upperReasons) == 0 {
			return []string{"visible frame upper bound"}
		}
		return edgeRange.upperReasons
	}
	return []string{"integer pixel rounding"}
}

// coopRoundedEdge ports CooperativeCornerResize.roundedEdge: rounds the edge to
// a whole point and keeps it within the whole-point part of the legal range.
// If the legal range holds no whole point, the rounded edge is returned.
func coopRoundedEdge(edge, legalMin, legalMax float64) float64 {
	rounded := math.Round(edge)
	integerMin := math.Ceil(legalMin)
	integerMax := math.Floor(legalMax)
	if integerMin > integerMax {
		return rounded
	}
	return coopClamp(rounded, integerMin, integerMax)
}

// coopNormalizedMinimumSize ports CooperativeCornerResize.normalizedMinimumSize:
// each dimension is at least one point.
func coopNormalizedMinimumSize(size coopSize) coopSize {
	return coopSize{Width: math.Max(1, size.Width), Height: math.Max(1, size.Height)}
}

// coopEffectiveMinimumSize ports CooperativeCornerResize.effectiveMinimumSize.
// A window that came out larger than planned has shown its real minimum, so
// that dimension becomes the new minimum.
func coopEffectiveMinimumSize(base coopSize, plannedFrame, actualFrame Rect, layoutTolerance float64) coopSize {
	normalizedBase := coopNormalizedMinimumSize(base)
	if actualFrame.isNull() {
		return normalizedBase
	}
	width := normalizedBase.Width
	if actualFrame.Width > plannedFrame.Width+layoutTolerance {
		width = math.Max(normalizedBase.Width, actualFrame.Width)
	}
	height := normalizedBase.Height
	if actualFrame.Height > plannedFrame.Height+layoutTolerance {
		height = math.Max(normalizedBase.Height, actualFrame.Height)
	}
	return coopSize{Width: width, Height: height}
}
