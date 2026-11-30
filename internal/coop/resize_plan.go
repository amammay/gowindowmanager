package coop

import (
	"fmt"
	"math"
	"strings"
)

// This file and // observed_boundary}.go are a pure port of upstream Rectangle's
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
// negative size), and width/height, which are raw. The MinX, MaxX, MinY and MaxY
// methods of geometry.Rect return the standardized values; Width and Height are
// read raw.
//
// Swift default arguments become the zero value of PlanOptions: zero gap,
// nil optionals, and an empty ActionDescription for the function's own default.

// Size is CGSize.
type Size struct{ Width, Height float64 }

// Candidate is CooperativeCornerResize.Candidate. A nil MinimumSize means
// the caller's fallback minimum applies.
type Candidate struct {
	ID          uint32
	Frame       Rect
	MinimumSize *Size
}

// AdjustmentKind is CooperativeCornerResize.Adjustment.Kind.
type AdjustmentKind int

const (
	KindMatchingFocusedFrame AdjustmentKind = iota
	KindAdjacent
)

// Adjustment is CooperativeCornerResize.Adjustment.
type Adjustment struct {
	ID       uint32
	OldFrame Rect
	NewFrame Rect
	Kind     AdjustmentKind
}

// ResizePlan is CooperativeCornerResize.Plan. DebugLog wording is not part
// of the contract; it is kept for diagnosis.
type ResizePlan struct {
	FocusedFrame Rect
	Adjustments  []Adjustment
	DebugLog     []string
}

// PlanOptions carries the optional arguments of upstream's plan,
// adjustments and correctionPlan. The zero value is upstream's default for
// each one.
type PlanOptions struct {
	// FocusedMinimumSize is focusedMinimumSize; nil falls back to the minimum.
	FocusedMinimumSize *Size
	// GapSize is gapSize (default 0).
	GapSize float64
	// CaptureTolerance is captureTolerance; nil uses the detection tolerance.
	CaptureTolerance *float64
	// MovedEdgeOverride is movedEdgeOverride; nil infers the edge from the frames.
	MovedEdgeOverride *MovedEdge
	// CandidateDiscoveryFrame is candidateDiscoveryFrame; nil uses the old frame.
	CandidateDiscoveryFrame *Rect
	// ActionDescription is actionDescription; empty uses the function's default.
	ActionDescription string
}

// Plan ports CooperativeCornerResize.plan. It returns nil when the frames
// are null, when no edge moved, or when no candidate is affected.
func Plan(oldFocusedFrame, newFocusedFrame, screenFrame Rect, candidates []Candidate,
	axis int, tolerance float64, minimumSize Size, opts PlanOptions) *ResizePlan {
	if oldFocusedFrame.IsNull() || newFocusedFrame.IsNull() || screenFrame.IsNull() {
		return nil
	}

	var movedEdge MovedEdge
	if opts.MovedEdgeOverride != nil {
		movedEdge = *opts.MovedEdgeOverride
	} else {
		edge, ok := movedEdgeFrom(oldFocusedFrame, newFocusedFrame, axis, tolerance)
		if !ok {
			return nil
		}
		movedEdge = edge
	}

	description := opts.ActionDescription
	if description == "" {
		description = "repeated cooperative resize"
	}

	fallbackMinimumSize := normalizedMinimumSize(minimumSize)
	focusedMinimumSize := fallbackMinimumSize
	if opts.FocusedMinimumSize != nil {
		focusedMinimumSize = normalizedMinimumSize(*opts.FocusedMinimumSize)
	}
	resolvedCaptureTolerance := tolerance
	resolvedPerpendicularCaptureTolerance := tolerance
	if opts.CaptureTolerance != nil {
		resolvedCaptureTolerance = *opts.CaptureTolerance
		resolvedPerpendicularCaptureTolerance = CaptureTolerance(screenFrame, perpendicularAxis(axis))
	}
	discoveryFrame := oldFocusedFrame
	if opts.CandidateDiscoveryFrame != nil {
		discoveryFrame = *opts.CandidateDiscoveryFrame
	}

	affected, affectedLog := affectedWindows(affectedRequest{
		discoveryFocusedFrame: discoveryFrame, newFocusedFrame: newFocusedFrame, screenFrame: screenFrame,
		candidates: candidates, movedEdge: movedEdge, tolerance: tolerance,
		captureTolerance: resolvedCaptureTolerance, perpendicularCaptureTolerance: resolvedPerpendicularCaptureTolerance,
		fallbackMinimumSize: fallbackMinimumSize, gapSize: opts.GapSize,
	})
	if len(affected) == 0 {
		return nil
	}

	oldEdge := edgeCoordinate(oldFocusedFrame, movedEdge)
	desiredEdge := edgeCoordinate(newFocusedFrame, movedEdge)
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

	edgeRange := edgeRange{min: axisMin(screenFrame, axis), max: axisMax(screenFrame, axis)}
	// constrainFocusedWindow: the focused window keeps its minimum size on its fixed side.
	constrainSameSideWindow(&edgeRange, "focused window", movedEdge, axis, newFocusedFrame,
		screenFrame, focusedMinimumSize)
	for _, aw := range affected {
		constrainAffectedWindow(&edgeRange, aw, movedEdge, axis, newFocusedFrame, screenFrame, opts.GapSize)
	}

	clampedEdge := roundedEdge(clamp(desiredEdge, edgeRange.min, edgeRange.max), edgeRange.min, edgeRange.max)
	focusedFrame := roundedFrameInsideVisibleFrame(
		frameWithMinimumSize(
			sameSideFrame(newFocusedFrame, movedEdge, axis, clampedEdge, newFocusedFrame, screenFrame),
			focusedMinimumSize, axis, screenFrame),
		screenFrame)
	proposedFocusedFrame := sameSideFrame(newFocusedFrame, movedEdge, axis, desiredEdge, newFocusedFrame, screenFrame)
	debugLog = append(debugLog,
		fmt.Sprintf("Cooperative resize proposed focused rectangle: %v", proposedFocusedFrame),
		fmt.Sprintf("Cooperative resize clamped focused rectangle: %v", focusedFrame))

	adjustments := make([]Adjustment, 0, len(affected))
	for _, aw := range affected {
		proposed := frameForAffectedWindow(aw, desiredEdge, movedEdge, axis, newFocusedFrame,
			screenFrame, opts.GapSize)
		clamped := clampedFrameForAffectedWindow(aw, clampedEdge, movedEdge, axis, newFocusedFrame,
			screenFrame, opts.GapSize)
		debugLog = append(debugLog,
			fmt.Sprintf("Cooperative resize proposed rectangle for %d: %v", aw.candidate.ID, proposed),
			fmt.Sprintf("Cooperative resize clamped rectangle for %d: %v", aw.candidate.ID, clamped))
		adjustments = append(adjustments, Adjustment{
			ID:       aw.candidate.ID,
			OldFrame: aw.candidate.Frame,
			NewFrame: clamped,
			Kind:     aw.kind,
		})
	}

	appliedDelta := clampedEdge - oldEdge
	if math.Abs(appliedDelta-requestedDelta) > 0.001 {
		reasons := reductionReasons(desiredEdge, edgeRange)
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize reduced requested movement from %g to %g: %s",
			requestedDelta, appliedDelta, strings.Join(reasons, "; ")))
	}
	if edgeRange.min > edgeRange.max {
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize layout over-constrained: legal shared-edge range %g...%g",
			edgeRange.min, edgeRange.max))
	}

	return &ResizePlan{FocusedFrame: focusedFrame, Adjustments: adjustments, DebugLog: debugLog}
}

// CorrectionRequest is the input of CorrectionPlan: the inputs of the plan being
// corrected, the plan itself, and the frames the applications actually accepted.
type CorrectionRequest struct {
	OldFocusedFrame, RequestedFocusedFrame Rect
	// PlannedPlan is the plan whose writes were attempted.
	PlannedPlan *ResizePlan
	ScreenFrame Rect
	Candidates  []Candidate
	// ActualFocusedFrame and ActualCandidateFramesByID are the frames read after
	// the writes, keyed by candidate identifier.
	ActualFocusedFrame         Rect
	ActualCandidateFramesByID  map[uint32]Rect
	Axis                       int
	Tolerance, LayoutTolerance float64
	MinimumSize                Size
	Options                    PlanOptions
}

// CorrectionPlan ports CooperativeCornerResize.correctionPlan. After the
// writes, it re-plans from the frames the applications actually accepted. It
// returns nil when every frame matches the plan within layoutTolerance.
func CorrectionPlan(req CorrectionRequest) *ResizePlan {
	oldFocusedFrame, requestedFocusedFrame := req.OldFocusedFrame, req.RequestedFocusedFrame
	plannedPlan, screenFrame, candidates := req.PlannedPlan, req.ScreenFrame, req.Candidates
	actualFocusedFrame, actualCandidateFramesByID := req.ActualFocusedFrame, req.ActualCandidateFramesByID
	axis, tolerance, layoutTolerance := req.Axis, req.Tolerance, req.LayoutTolerance
	minimumSize, opts := req.MinimumSize, req.Options
	if !needsSettling(plannedPlan, screenFrame, actualFocusedFrame, actualCandidateFramesByID, layoutTolerance) {
		return nil
	}

	fallbackMinimumSize := normalizedMinimumSize(minimumSize)
	focusedBase := fallbackMinimumSize
	if opts.FocusedMinimumSize != nil {
		focusedBase = *opts.FocusedMinimumSize
	}
	effectiveFocusedMinimumSize := effectiveMinimumSize(focusedBase, plannedPlan.FocusedFrame,
		actualFocusedFrame, layoutTolerance)
	effectiveCandidates := candidatesWithRealizedMinimums(candidates, plannedPlan.Adjustments,
		actualCandidateFramesByID, fallbackMinimumSize, layoutTolerance)

	description := opts.ActionDescription
	if description == "" {
		description = "cooperative resize settling pass"
	}
	correctedPlan := Plan(oldFocusedFrame, requestedFocusedFrame, screenFrame, effectiveCandidates, axis,
		tolerance, minimumSize, PlanOptions{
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

// needsSettling reports whether the focused window or a planned neighbor with
// a read frame is off the plan.
func needsSettling(plan *ResizePlan, screenFrame, actualFocusedFrame Rect,
	actualCandidateFramesByID map[uint32]Rect, layoutTolerance float64) bool {
	if frameNeedsCorrection(plan.FocusedFrame, actualFocusedFrame, screenFrame, layoutTolerance) {
		return true
	}
	for _, adjustment := range plan.Adjustments {
		actualFrame, ok := actualCandidateFramesByID[adjustment.ID]
		if ok && frameNeedsCorrection(adjustment.NewFrame, actualFrame, screenFrame, layoutTolerance) {
			return true
		}
	}
	return false
}

// candidatesWithRealizedMinimums is the candidates as the settling pass plans
// with them: a planned neighbor with a read frame takes the minimum size its write
// revealed, and the others are unchanged.
func candidatesWithRealizedMinimums(candidates []Candidate, planned []Adjustment,
	actualCandidateFramesByID map[uint32]Rect, fallbackMinimumSize Size, layoutTolerance float64) []Candidate {
	plannedAdjustmentsByID := make(map[uint32]Adjustment, len(planned))
	for _, adjustment := range planned {
		plannedAdjustmentsByID[adjustment.ID] = adjustment
	}
	effective := make([]Candidate, 0, len(candidates))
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
		effectiveMinimum := effectiveMinimumSize(base, plannedAdjustment.NewFrame, actualFrame, layoutTolerance)
		effective = append(effective, Candidate{
			ID:          candidate.ID,
			Frame:       candidate.Frame,
			MinimumSize: &effectiveMinimum,
		})
	}
	return effective
}
