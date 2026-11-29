package main

import (
	"fmt"
	"math"
	"strings"
)

// This file and cooperative_{rect,axes,edge_detection,neighbors,constraints,frames,
// observed_boundary}.go are a pure port of upstream Rectangle's
// CooperativeCornerResize/CooperativeCornerResize.swift: the planner that
// decides which neighbors give up or take room when a focused window resizes
// against a shared edge, and the settling pass that corrects a plan after the
// applications refuse some of the writes. It has no native calls.
//
// Coordinate space: upstream's planner works in the frames its coordinator
// passes it, which are the candidates' AX frames flipped with
// CGRect.screenFlipped (bottom-left origin, y grows upward) and the screen's
// Cocoa visible frame. In that space the `top` edge is maxY and the `bottom`
// edge is minY, as in edgeCoordinate below. The Go repo's Rect is top-left
// (native_darwin.m converts visible frames to top-left), so a caller must
// flip frames into this space, or swap the vertical edge labels, before it
// calls the planner. This file does not flip.
//
// CGRect semantics: upstream reads CGRect.minX/maxX/minY/maxY, which are
// standardized (the min and max of origin and origin plus size, even for a
// negative size), and width/height, which are raw. The stdMin*/stdMax* methods
// in cooperative_rect.go return the standardized values; Width and Height are read raw.
//
// Swift default arguments become the zero value of coopPlanOptions: zero gap,
// nil optionals, and an empty ActionDescription for the function's own default.

// coopSize is CGSize.
type coopSize struct{ Width, Height float64 }

// coopCandidate is CooperativeCornerResize.Candidate. A nil MinimumSize means
// the caller's fallback minimum applies.
type coopCandidate struct {
	ID          uint32
	Frame       Rect
	MinimumSize *coopSize
}

// coopAdjustmentKind is CooperativeCornerResize.Adjustment.Kind.
type coopAdjustmentKind int

const (
	coopKindMatchingFocusedFrame coopAdjustmentKind = iota
	coopKindAdjacent
)

// coopAdjustment is CooperativeCornerResize.Adjustment.
type coopAdjustment struct {
	ID       uint32
	OldFrame Rect
	NewFrame Rect
	Kind     coopAdjustmentKind
}

// coopResizePlan is CooperativeCornerResize.Plan. DebugLog wording is not part
// of the contract; it is kept for diagnosis.
type coopResizePlan struct {
	FocusedFrame Rect
	Adjustments  []coopAdjustment
	DebugLog     []string
}

// coopPlanOptions carries the optional arguments of upstream's plan,
// adjustments and correctionPlan. The zero value is upstream's default for
// each one.
type coopPlanOptions struct {
	// FocusedMinimumSize is focusedMinimumSize; nil falls back to the minimum.
	FocusedMinimumSize *coopSize
	// GapSize is gapSize (default 0).
	GapSize float64
	// CaptureTolerance is captureTolerance; nil uses the detection tolerance.
	CaptureTolerance *float64
	// MovedEdgeOverride is movedEdgeOverride; nil infers the edge from the frames.
	MovedEdgeOverride *coopMovedEdge
	// CandidateDiscoveryFrame is candidateDiscoveryFrame; nil uses the old frame.
	CandidateDiscoveryFrame *Rect
	// ActionDescription is actionDescription; empty uses the function's default.
	ActionDescription string
}

// coopAdjustments ports CooperativeCornerResize.adjustments: the adjustments
// of the plan, or none. It does not take a focused minimum, so that field of
// opts is ignored.
func coopAdjustments(oldFocusedFrame, newFocusedFrame, screenFrame Rect, candidates []coopCandidate,
	axis int, tolerance float64, minimumSize coopSize, opts coopPlanOptions) []coopAdjustment {
	opts.FocusedMinimumSize = nil
	plan := coopPlan(oldFocusedFrame, newFocusedFrame, screenFrame, candidates, axis, tolerance,
		minimumSize, opts)
	if plan == nil {
		return nil
	}
	return plan.Adjustments
}

// coopPlan ports CooperativeCornerResize.plan. It returns nil when the frames
// are null, when no edge moved, or when no candidate is affected.
func coopPlan(oldFocusedFrame, newFocusedFrame, screenFrame Rect, candidates []coopCandidate,
	axis int, tolerance float64, minimumSize coopSize, opts coopPlanOptions) *coopResizePlan {
	if oldFocusedFrame.isNull() || newFocusedFrame.isNull() || screenFrame.isNull() {
		return nil
	}

	var movedEdge coopMovedEdge
	if opts.MovedEdgeOverride != nil {
		movedEdge = *opts.MovedEdgeOverride
	} else {
		edge, ok := coopMovedEdgeFrom(oldFocusedFrame, newFocusedFrame, axis, tolerance)
		if !ok {
			return nil
		}
		movedEdge = edge
	}

	description := opts.ActionDescription
	if description == "" {
		description = "repeated cooperative resize"
	}

	fallbackMinimumSize := coopNormalizedMinimumSize(minimumSize)
	focusedMinimumSize := fallbackMinimumSize
	if opts.FocusedMinimumSize != nil {
		focusedMinimumSize = coopNormalizedMinimumSize(*opts.FocusedMinimumSize)
	}
	resolvedCaptureTolerance := tolerance
	resolvedPerpendicularCaptureTolerance := tolerance
	if opts.CaptureTolerance != nil {
		resolvedCaptureTolerance = *opts.CaptureTolerance
		resolvedPerpendicularCaptureTolerance = coopCaptureTolerance(screenFrame, coopPerpendicularAxis(axis))
	}
	discoveryFrame := oldFocusedFrame
	if opts.CandidateDiscoveryFrame != nil {
		discoveryFrame = *opts.CandidateDiscoveryFrame
	}

	affected, affectedLog := coopAffectedWindows(discoveryFrame, newFocusedFrame, screenFrame, candidates,
		movedEdge, tolerance, resolvedCaptureTolerance, resolvedPerpendicularCaptureTolerance,
		fallbackMinimumSize, opts.GapSize)
	if len(affected) == 0 {
		return nil
	}

	oldEdge := coopEdgeCoordinate(oldFocusedFrame, movedEdge)
	desiredEdge := coopEdgeCoordinate(newFocusedFrame, movedEdge)
	requestedDelta := desiredEdge - oldEdge
	affectedNames := make([]string, 0, len(affected))
	for _, aw := range affected {
		affectedNames = append(affectedNames, fmt.Sprintf("%d (%s)", aw.candidate.ID, aw.inclusionReason))
	}
	debugLog := []string{
		fmt.Sprintf("Cooperative resize action type: %s", description),
		fmt.Sprintf("Cooperative resize visible frame: %v", screenFrame),
		fmt.Sprintf("Cooperative resize configured gap: %g", opts.GapSize),
		fmt.Sprintf("Cooperative resize detection tolerance: %g", tolerance),
		fmt.Sprintf("Cooperative resize aggressive capture tolerance: axis %g, perpendicular %g",
			resolvedCaptureTolerance, resolvedPerpendicularCaptureTolerance),
		fmt.Sprintf("Cooperative resize requested delta: %g", requestedDelta),
		fmt.Sprintf("Cooperative resize affected windows: %s", strings.Join(affectedNames, ", ")),
	}
	debugLog = append(debugLog, affectedLog...)

	edgeRange := coopEdgeRange{min: coopAxisMin(screenFrame, axis), max: coopAxisMax(screenFrame, axis)}
	// constrainFocusedWindow: the focused window keeps its minimum size on its fixed side.
	coopConstrainSameSideWindow(&edgeRange, "focused window", movedEdge, axis, newFocusedFrame,
		screenFrame, focusedMinimumSize)
	for _, aw := range affected {
		coopConstrainAffectedWindow(&edgeRange, aw, movedEdge, axis, newFocusedFrame, screenFrame, opts.GapSize)
	}

	clampedEdge := coopRoundedEdge(coopClamp(desiredEdge, edgeRange.min, edgeRange.max), edgeRange.min, edgeRange.max)
	focusedFrame := roundedFrameInsideVisibleFrame(
		coopFrameWithMinimumSize(
			coopSameSideFrame(newFocusedFrame, movedEdge, axis, clampedEdge, newFocusedFrame, screenFrame),
			focusedMinimumSize, axis, screenFrame),
		screenFrame)
	proposedFocusedFrame := coopSameSideFrame(newFocusedFrame, movedEdge, axis, desiredEdge, newFocusedFrame, screenFrame)
	debugLog = append(debugLog,
		fmt.Sprintf("Cooperative resize proposed focused rectangle: %v", proposedFocusedFrame),
		fmt.Sprintf("Cooperative resize clamped focused rectangle: %v", focusedFrame))

	adjustments := make([]coopAdjustment, 0, len(affected))
	for _, aw := range affected {
		proposed := coopFrameForAffectedWindow(aw, desiredEdge, movedEdge, axis, newFocusedFrame,
			screenFrame, opts.GapSize)
		clamped := coopClampedFrameForAffectedWindow(aw, clampedEdge, movedEdge, axis, newFocusedFrame,
			screenFrame, opts.GapSize)
		debugLog = append(debugLog,
			fmt.Sprintf("Cooperative resize proposed rectangle for %d: %v", aw.candidate.ID, proposed),
			fmt.Sprintf("Cooperative resize clamped rectangle for %d: %v", aw.candidate.ID, clamped))
		adjustments = append(adjustments, coopAdjustment{
			ID:       aw.candidate.ID,
			OldFrame: aw.candidate.Frame,
			NewFrame: clamped,
			Kind:     aw.kind,
		})
	}

	appliedDelta := clampedEdge - oldEdge
	if math.Abs(appliedDelta-requestedDelta) > 0.001 {
		reasons := coopReductionReasons(desiredEdge, edgeRange)
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize reduced requested movement from %g to %g: %s",
			requestedDelta, appliedDelta, strings.Join(reasons, "; ")))
	}
	if edgeRange.min > edgeRange.max {
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize layout over-constrained: legal shared-edge range %g...%g",
			edgeRange.min, edgeRange.max))
	}

	return &coopResizePlan{FocusedFrame: focusedFrame, Adjustments: adjustments, DebugLog: debugLog}
}

// coopCorrectionPlan ports CooperativeCornerResize.correctionPlan. After the
// writes, it re-plans from the frames the applications actually accepted. It
// returns nil when every frame matches the plan within layoutTolerance.
func coopCorrectionPlan(oldFocusedFrame, requestedFocusedFrame Rect, plannedPlan *coopResizePlan,
	screenFrame Rect, candidates []coopCandidate, actualFocusedFrame Rect,
	actualCandidateFramesByID map[uint32]Rect, axis int, tolerance, layoutTolerance float64,
	minimumSize coopSize, opts coopPlanOptions) *coopResizePlan {
	if !coopNeedsSettling(plannedPlan, screenFrame, actualFocusedFrame, actualCandidateFramesByID, layoutTolerance) {
		return nil
	}

	fallbackMinimumSize := coopNormalizedMinimumSize(minimumSize)
	focusedBase := fallbackMinimumSize
	if opts.FocusedMinimumSize != nil {
		focusedBase = *opts.FocusedMinimumSize
	}
	effectiveFocusedMinimumSize := coopEffectiveMinimumSize(focusedBase, plannedPlan.FocusedFrame,
		actualFocusedFrame, layoutTolerance)
	effectiveCandidates := coopCandidatesWithRealizedMinimums(candidates, plannedPlan.Adjustments,
		actualCandidateFramesByID, fallbackMinimumSize, layoutTolerance)

	description := opts.ActionDescription
	if description == "" {
		description = "cooperative resize settling pass"
	}
	correctedPlan := coopPlan(oldFocusedFrame, requestedFocusedFrame, screenFrame, effectiveCandidates, axis,
		tolerance, minimumSize, coopPlanOptions{
			FocusedMinimumSize:      &effectiveFocusedMinimumSize,
			GapSize:                 opts.GapSize,
			CaptureTolerance:        opts.CaptureTolerance,
			MovedEdgeOverride:       opts.MovedEdgeOverride,
			CandidateDiscoveryFrame: opts.CandidateDiscoveryFrame,
			ActionDescription:       description,
		})
	if correctedPlan == nil {
		return nil
	}

	correctedPlan.DebugLog = append([]string{"Cooperative resize settling pass: actual frames rejected planned layout"},
		correctedPlan.DebugLog...)
	return correctedPlan
}

// coopNeedsSettling reports whether the focused window or a planned neighbor with
// a read frame is off the plan.
func coopNeedsSettling(plan *coopResizePlan, screenFrame, actualFocusedFrame Rect,
	actualCandidateFramesByID map[uint32]Rect, layoutTolerance float64) bool {
	if coopFrameNeedsCorrection(plan.FocusedFrame, actualFocusedFrame, screenFrame, layoutTolerance) {
		return true
	}
	for _, adjustment := range plan.Adjustments {
		actualFrame, ok := actualCandidateFramesByID[adjustment.ID]
		if ok && coopFrameNeedsCorrection(adjustment.NewFrame, actualFrame, screenFrame, layoutTolerance) {
			return true
		}
	}
	return false
}

// coopCandidatesWithRealizedMinimums is the candidates as the settling pass plans
// with them: a planned neighbor with a read frame takes the minimum size its write
// revealed, and the others are unchanged.
func coopCandidatesWithRealizedMinimums(candidates []coopCandidate, planned []coopAdjustment,
	actualCandidateFramesByID map[uint32]Rect, fallbackMinimumSize coopSize, layoutTolerance float64) []coopCandidate {
	plannedAdjustmentsByID := make(map[uint32]coopAdjustment, len(planned))
	for _, adjustment := range planned {
		plannedAdjustmentsByID[adjustment.ID] = adjustment
	}
	effective := make([]coopCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		plannedAdjustment, plannedOK := plannedAdjustmentsByID[candidate.ID]
		actualFrame, actualOK := actualCandidateFramesByID[candidate.ID]
		if !plannedOK || !actualOK {
			effective = append(effective, candidate)
			continue
		}
		base := fallbackMinimumSize
		if candidate.MinimumSize != nil {
			base = *candidate.MinimumSize
		}
		effectiveMinimum := coopEffectiveMinimumSize(base, plannedAdjustment.NewFrame, actualFrame, layoutTolerance)
		effective = append(effective, coopCandidate{
			ID:          candidate.ID,
			Frame:       candidate.Frame,
			MinimumSize: &effectiveMinimum,
		})
	}
	return effective
}
