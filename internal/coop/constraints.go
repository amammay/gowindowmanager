package coop

import (
	"fmt"
	"math"
)

// Constraint solving: the legal interval of the shared edge and the minimum sizes
// that bound it.

// edgeRange is CooperativeCornerResize.EdgeRange: the legal interval for
// the shared edge, with the reasons that set each bound.
type edgeRange struct {
	min, max     float64
	lowerReasons []string
	upperReasons []string
}

// requireMin ports EdgeRange.requireMin.
func (e *edgeRange) requireMin(value float64, reason string) {
	if value > e.min+0.001 {
		e.min = value
		e.lowerReasons = []string{reason}
	} else if math.Abs(value-e.min) <= 0.001 {
		e.lowerReasons = append(e.lowerReasons, reason)
	}
}

// requireMax ports EdgeRange.requireMax.
func (e *edgeRange) requireMax(value float64, reason string) {
	if value < e.max-0.001 {
		e.max = value
		e.upperReasons = []string{reason}
	} else if math.Abs(value-e.max) <= 0.001 {
		e.upperReasons = append(e.upperReasons, reason)
	}
}

// constrainSameSideWindow ports CooperativeCornerResize.constrainSameSideWindow.
// The window keeps its minimum size on the side that stays fixed.
func constrainSameSideWindow(edgeRange *edgeRange, label string, movedEdge MovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, minimumSize Size) {
	minimumAxisSize := axisSize(minimumSize, axis)
	switch movedEdge {
	case edgeRight, edgeTop:
		fixedMin := clamp(axisMin(newFocusedFrame, axis), axisMin(screenFrame, axis), axisMax(screenFrame, axis))
		edgeRange.requireMin(fixedMin+minimumAxisSize, fmt.Sprintf("%s minimum %s", label, axisSizeName(axis)))
	default:
		fixedMax := clamp(axisMax(newFocusedFrame, axis), axisMin(screenFrame, axis), axisMax(screenFrame, axis))
		edgeRange.requireMax(fixedMax-minimumAxisSize, fmt.Sprintf("%s minimum %s", label, axisSizeName(axis)))
	}
}

// constrainAdjacentWindow ports CooperativeCornerResize.constrainAdjacentWindow.
// The adjacent window keeps its minimum size inside the visible frame, past the gap.
func constrainAdjacentWindow(edgeRange *edgeRange, label string, movedEdge MovedEdge,
	axis int, candidateFrame, screenFrame Rect, minimumSize Size, gapSize float64) {
	minimumAxisSize := axisSize(minimumSize, axis)
	reason := fmt.Sprintf("%s minimum %s inside visible frame with gap", label, axisSizeName(axis))
	switch movedEdge {
	case edgeRight, edgeTop:
		outerMax := math.Min(axisMax(candidateFrame, axis), axisMax(screenFrame, axis))
		edgeRange.requireMax(outerMax-gapSize-minimumAxisSize, reason)
	default:
		outerMin := math.Max(axisMin(candidateFrame, axis), axisMin(screenFrame, axis))
		edgeRange.requireMin(outerMin+gapSize+minimumAxisSize, reason)
	}
}

// constrainAffectedWindow ports CooperativeCornerResize.constrainAffectedWindow.
func constrainAffectedWindow(edgeRange *edgeRange, aw affectedWindow, movedEdge MovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) {
	label := fmt.Sprintf("window %d", aw.candidate.ID)
	switch aw.role {
	case roleMatchingFocusedFrame, roleMatchingMovingSpan:
		constrainSameSideWindow(edgeRange, label, movedEdge, axis, newFocusedFrame, screenFrame, aw.minimumSize)
	case roleAdjacent:
		constrainAdjacentWindow(edgeRange, label, movedEdge, axis, aw.layoutFrame, screenFrame,
			aw.minimumSize, gapSize)
	}
}

// reductionReasons ports CooperativeCornerResize.reductionReasons.
func reductionReasons(desiredEdge float64, edgeRange edgeRange) []string {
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

// roundedEdge ports CooperativeCornerResize.roundedEdge: rounds the edge to
// a whole point and keeps it within the whole-point part of the legal range.
// If the legal range holds no whole point, the rounded edge is returned.
func roundedEdge(edge, legalMin, legalMax float64) float64 {
	rounded := math.Round(edge)
	integerMin := math.Ceil(legalMin)
	integerMax := math.Floor(legalMax)
	if integerMin > integerMax {
		return rounded
	}
	return clamp(rounded, integerMin, integerMax)
}

// normalizedMinimumSize ports CooperativeCornerResize.normalizedMinimumSize:
// each dimension is at least one point.
func normalizedMinimumSize(size Size) Size {
	return Size{Width: math.Max(1, size.Width), Height: math.Max(1, size.Height)}
}

// effectiveMinimumSize ports CooperativeCornerResize.effectiveMinimumSize.
// A window that came out larger than planned has shown its real minimum, so
// that dimension becomes the new minimum.
func effectiveMinimumSize(base Size, plannedFrame, actualFrame Rect, layoutTolerance float64) Size {
	normalizedBase := normalizedMinimumSize(base)
	if actualFrame.IsNull() {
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
	return Size{Width: width, Height: height}
}
