package main

import (
	"fmt"
	"math"
	"strings"
)

// This file is a pure port of upstream Rectangle's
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
// below return the standardized values; Width and Height are read raw.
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

// coopMovedEdge is CooperativeCornerResize.MovedEdge.
type coopMovedEdge int

const (
	coopEdgeLeft coopMovedEdge = iota
	coopEdgeRight
	coopEdgeTop
	coopEdgeBottom
)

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

// coopRole is CooperativeCornerResize.AffectedRole.
type coopRole int

const (
	coopRoleMatchingFocusedFrame coopRole = iota
	coopRoleMatchingMovingSpan
	coopRoleAdjacent
)

func (r coopRole) String() string {
	switch r {
	case coopRoleMatchingFocusedFrame:
		return "matchingFocusedFrame"
	case coopRoleMatchingMovingSpan:
		return "matchingMovingSpan"
	case coopRoleAdjacent:
		return "adjacent"
	}
	return "unknown"
}

// coopAffectedWindow is CooperativeCornerResize.AffectedWindow.
type coopAffectedWindow struct {
	candidate       coopCandidate
	layoutFrame     Rect
	role            coopRole
	kind            coopAdjustmentKind
	minimumSize     coopSize
	inclusionReason string
}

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

// coopObservedBoundary is CooperativeCornerResize.ObservedCornerBoundary.
type coopObservedBoundary struct {
	edge                      float64
	priority                  int
	distanceFromRequestedEdge float64
	id                        uint32
}

// --- CGRect helpers -------------------------------------------------------

// isNull reports CGRectIsNull: an infinite origin with zero size, as
// CGRect.null.
func (r Rect) isNull() bool {
	return math.IsInf(r.X, 1) && math.IsInf(r.Y, 1) && r.Width == 0 && r.Height == 0
}

// coopNullRect is CGRect.null.
func coopNullRect() Rect { return Rect{X: math.Inf(1), Y: math.Inf(1)} }

// stdMinX is CGRect.minX: the smaller of origin.x and origin.x + width.
func (r Rect) stdMinX() float64 { return math.Min(r.X, r.X+r.Width) }

// stdMaxX is CGRect.maxX: the larger of origin.x and origin.x + width.
func (r Rect) stdMaxX() float64 { return math.Max(r.X, r.X+r.Width) }

// stdMinY is CGRect.minY.
func (r Rect) stdMinY() float64 { return math.Min(r.Y, r.Y+r.Height) }

// stdMaxY is CGRect.maxY.
func (r Rect) stdMaxY() float64 { return math.Max(r.Y, r.Y+r.Height) }

// standardized is CGRect.standardized: the same area with a positive size.
func (r Rect) standardized() Rect {
	return Rect{r.stdMinX(), r.stdMinY(), r.stdMaxX() - r.stdMinX(), r.stdMaxY() - r.stdMinY()}
}

// intersection is CGRectIntersection. It returns CGRect.null when either rect
// is null or when they share no area. Rects that only touch along an edge
// share no area, so they also give null, which makes intersects false.
func (r Rect) intersection(o Rect) Rect {
	if r.isNull() || o.isNull() {
		return coopNullRect()
	}
	x0 := math.Max(r.stdMinX(), o.stdMinX())
	x1 := math.Min(r.stdMaxX(), o.stdMaxX())
	y0 := math.Max(r.stdMinY(), o.stdMinY())
	y1 := math.Min(r.stdMaxY(), o.stdMaxY())
	// CoreGraphics returns a zero-width or zero-height rect for rects that
	// touch along an edge or at a corner, and null only when they are apart
	// (checked against CGRect on macOS).
	if x1 < x0 || y1 < y0 {
		return coopNullRect()
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// intersects is CGRect.intersects. Rects that only touch along an edge do not
// intersect, while a zero-width rect inside the other does (checked against
// CGRect on macOS).
func (r Rect) intersects(o Rect) bool {
	if r.isNull() || o.isNull() {
		return false
	}
	return !(r.stdMaxX() <= o.stdMinX() || o.stdMaxX() <= r.stdMinX() || r.stdMaxY() <= o.stdMinY() || o.stdMaxY() <= r.stdMinY())
}

// insetBy is CGRectInset on the standardized rect. A negative inset grows the
// rect. A null rect stays null.
func (r Rect) insetBy(dx, dy float64) Rect {
	if r.isNull() {
		return r
	}
	s := r.standardized()
	return Rect{s.X + dx, s.Y + dy, s.Width - 2*dx, s.Height - 2*dy}
}

// contains is CGRect.contains: true when o lies within r, edges included. A
// null rect on either side gives false.
func (r Rect) contains(o Rect) bool {
	if r.isNull() || o.isNull() {
		return false
	}
	return o.stdMinX() >= r.stdMinX() && o.stdMaxX() <= r.stdMaxX() &&
		o.stdMinY() >= r.stdMinY() && o.stdMaxY() <= r.stdMaxY()
}

// --- Public planner surface -----------------------------------------------

// coopDetectionTolerance ports CooperativeCornerResize.detectionTolerance.
// Upstream does not use the configured gap; the parameter is kept for parity.
func coopDetectionTolerance(screen Rect, configuredGap float64) float64 {
	proportional := math.Min(screen.Width, screen.Height) * 0.015
	return math.Min(24, math.Max(8, proportional))
}

// coopCaptureTolerance ports CooperativeCornerResize.captureTolerance. The
// axis is the one whose screen dimension scales the tolerance.
func coopCaptureTolerance(screen Rect, axis int) float64 {
	dimension := screen.Height
	if axis == cornerCycleExpansionHorizontal {
		dimension = screen.Width
	}
	return math.Min(96, math.Max(8, dimension*0.08))
}

// coopFramesDiffer ports CooperativeCornerResize.framesDiffer. Two null rects
// are equal; a null rect differs from a non-null one.
func coopFramesDiffer(lhs, rhs Rect, tolerance float64) bool {
	if lhs.isNull() || rhs.isNull() {
		return lhs.isNull() != rhs.isNull()
	}
	return math.Abs(lhs.stdMinX()-rhs.stdMinX()) > tolerance ||
		math.Abs(lhs.stdMinY()-rhs.stdMinY()) > tolerance ||
		math.Abs(lhs.Width-rhs.Width) > tolerance ||
		math.Abs(lhs.Height-rhs.Height) > tolerance
}

// coopFrameNeedsApplication ports CooperativeCornerResize.frameNeedsApplication:
// whether the current frame is off the solved frame or outside the screen.
func coopFrameNeedsApplication(currentFrame, solvedFrame, screenFrame Rect, layoutTolerance float64) bool {
	return coopFrameNeedsCorrection(solvedFrame, currentFrame, screenFrame, layoutTolerance)
}

// coopFocusedFramePreservingOccupiedCell ports
// CooperativeCornerResize.focusedFramePreservingOccupiedCell. It forwards to
// the realized-boundary resolver with no gap.
func coopFocusedFramePreservingOccupiedCell(requestedFocusedFrame, screenFrame Rect,
	candidates []coopCandidate, axis int, movedEdge coopMovedEdge, tolerance float64) Rect {
	return coopFocusedFrameResolvingRealizedCornerBoundary(requestedFocusedFrame, screenFrame,
		candidates, axis, movedEdge, tolerance, 0)
}

// coopFocusedFrameResolvingRealizedCornerBoundary ports
// CooperativeCornerResize.focusedFrameResolvingRealizedCornerBoundary. When a
// neighbor already occupies the requested edge, the focused frame is pulled
// back to the observed boundary. Otherwise the requested frame is returned.
func coopFocusedFrameResolvingRealizedCornerBoundary(requestedFocusedFrame, screenFrame Rect,
	candidates []coopCandidate, axis int, movedEdge coopMovedEdge, tolerance float64, gapSize float64) Rect {
	if requestedFocusedFrame.isNull() || screenFrame.isNull() {
		return requestedFocusedFrame
	}

	desiredEdge := coopEdgeCoordinate(requestedFocusedFrame, movedEdge)
	observed, ok := coopObservedCornerBoundary(requestedFocusedFrame, screenFrame, candidates, axis,
		movedEdge, desiredEdge, tolerance, gapSize)
	if !ok || !(math.Abs(observed.edge-desiredEdge) > tolerance) {
		return requestedFocusedFrame
	}

	return roundedFrameInsideVisibleFrame(
		coopSameSideFrame(requestedFocusedFrame, movedEdge, axis, observed.edge, requestedFocusedFrame, screenFrame),
		screenFrame)
}

// coopIsSideSwitch ports CooperativeCornerResize.isSideSwitch. Both edges on
// the axis moved, so the window jumped to the other side and no neighbor gives way.
func coopIsSideSwitch(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) bool {
	if axis == cornerCycleExpansionHorizontal {
		return math.Abs(oldFocusedFrame.stdMinX()-newFocusedFrame.stdMinX()) > tolerance &&
			math.Abs(oldFocusedFrame.stdMaxX()-newFocusedFrame.stdMaxX()) > tolerance
	}
	return math.Abs(oldFocusedFrame.stdMinY()-newFocusedFrame.stdMinY()) > tolerance &&
		math.Abs(oldFocusedFrame.stdMaxY()-newFocusedFrame.stdMaxY()) > tolerance
}

// coopMovedEdgeFrom ports CooperativeCornerResize.movedEdge(from:to:axis:tolerance:).
// It returns false when neither edge on the axis moved, or when both did.
func coopMovedEdgeFrom(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) (coopMovedEdge, bool) {
	if axis == cornerCycleExpansionHorizontal {
		leftMoved := math.Abs(oldFocusedFrame.stdMinX()-newFocusedFrame.stdMinX()) > tolerance
		rightMoved := math.Abs(oldFocusedFrame.stdMaxX()-newFocusedFrame.stdMaxX()) > tolerance
		if leftMoved == rightMoved {
			return 0, false
		}
		if leftMoved {
			return coopEdgeLeft, true
		}
		return coopEdgeRight, true
	}
	bottomMoved := math.Abs(oldFocusedFrame.stdMinY()-newFocusedFrame.stdMinY()) > tolerance
	topMoved := math.Abs(oldFocusedFrame.stdMaxY()-newFocusedFrame.stdMaxY()) > tolerance
	if bottomMoved == topMoved {
		return 0, false
	}
	if bottomMoved {
		return coopEdgeBottom, true
	}
	return coopEdgeTop, true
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
		proposed := coopProposedFrameForAffectedWindow(aw, desiredEdge, movedEdge, axis, newFocusedFrame,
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
	plannedAdjustmentsByID := make(map[uint32]coopAdjustment, len(plannedPlan.Adjustments))
	for _, adjustment := range plannedPlan.Adjustments {
		plannedAdjustmentsByID[adjustment.ID] = adjustment
	}
	focusedNeedsCorrection := coopFrameNeedsCorrection(plannedPlan.FocusedFrame, actualFocusedFrame,
		screenFrame, layoutTolerance)
	cooperatingNeedsCorrection := false
	for _, adjustment := range plannedPlan.Adjustments {
		actualFrame, ok := actualCandidateFramesByID[adjustment.ID]
		if !ok {
			continue
		}
		if coopFrameNeedsCorrection(adjustment.NewFrame, actualFrame, screenFrame, layoutTolerance) {
			cooperatingNeedsCorrection = true
			break
		}
	}
	if !focusedNeedsCorrection && !cooperatingNeedsCorrection {
		return nil
	}

	fallbackMinimumSize := coopNormalizedMinimumSize(minimumSize)
	focusedBase := fallbackMinimumSize
	if opts.FocusedMinimumSize != nil {
		focusedBase = *opts.FocusedMinimumSize
	}
	effectiveFocusedMinimumSize := coopEffectiveMinimumSize(focusedBase, plannedPlan.FocusedFrame,
		actualFocusedFrame, layoutTolerance)
	effectiveCandidates := make([]coopCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		plannedAdjustment, plannedOK := plannedAdjustmentsByID[candidate.ID]
		actualFrame, actualOK := actualCandidateFramesByID[candidate.ID]
		if !plannedOK || !actualOK {
			effectiveCandidates = append(effectiveCandidates, candidate)
			continue
		}
		base := fallbackMinimumSize
		if candidate.MinimumSize != nil {
			base = *candidate.MinimumSize
		}
		effectiveMinimum := coopEffectiveMinimumSize(base, plannedAdjustment.NewFrame, actualFrame, layoutTolerance)
		effectiveCandidates = append(effectiveCandidates, coopCandidate{
			ID:          candidate.ID,
			Frame:       candidate.Frame,
			MinimumSize: &effectiveMinimum,
		})
	}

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

	debugLog := append([]string{"Cooperative resize settling pass: actual frames rejected planned layout"}, correctedPlan.DebugLog...)
	return &coopResizePlan{
		FocusedFrame: correctedPlan.FocusedFrame,
		Adjustments:  correctedPlan.Adjustments,
		DebugLog:     debugLog,
	}
}

// coopFocusedWindowIsExpanding ports CooperativeCornerResize.focusedWindowIsExpanding.
func coopFocusedWindowIsExpanding(oldFrame, newFrame Rect, axis int) bool {
	if axis == cornerCycleExpansionHorizontal {
		return newFrame.Width > oldFrame.Width
	}
	return newFrame.Height > oldFrame.Height
}

// --- Affected windows -----------------------------------------------------

// coopAffectedWindows ports CooperativeCornerResize.affectedWindows. Matching
// windows come first (matching the focused frame, then the moving span), then
// adjacent ones, each in candidate order.
func coopAffectedWindows(discoveryFocusedFrame, newFocusedFrame, screenFrame Rect, candidates []coopCandidate,
	movedEdge coopMovedEdge, tolerance, captureTolerance, perpendicularCaptureTolerance float64,
	fallbackMinimumSize coopSize, gapSize float64) ([]coopAffectedWindow, []string) {
	var matchingFocusedFrame, matchingMovingSpan, adjacent []coopAffectedWindow
	var debugLog []string

	for _, candidate := range candidates {
		if candidate.Frame.isNull() {
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: null frame", candidate.ID))
			continue
		}
		if !screenFrame.intersects(candidate.Frame) {
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: outside visible frame", candidate.ID))
			continue
		}

		minimumSize := fallbackMinimumSize
		if candidate.MinimumSize != nil {
			minimumSize = coopNormalizedMinimumSize(*candidate.MinimumSize)
		}
		strictLayoutFrame := coopNormalizedFullSpanFrame(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance)

		if coopApproximatelyMatchesFrame(candidate.Frame, discoveryFocusedFrame, tolerance) {
			matchingFocusedFrame = append(matchingFocusedFrame, coopAffectedWindow{
				candidate:       candidate,
				layoutFrame:     strictLayoutFrame,
				role:            coopRoleMatchingFocusedFrame,
				kind:            coopKindMatchingFocusedFrame,
				minimumSize:     minimumSize,
				inclusionReason: "matches focused frame",
			})
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: matches focused frame", candidate.ID))
			continue
		}

		if coopMatchesMovingSpan(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance) &&
			coopIsSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance) {
			matchingMovingSpan = append(matchingMovingSpan, coopAffectedWindow{
				candidate:       candidate,
				layoutFrame:     strictLayoutFrame,
				role:            coopRoleMatchingMovingSpan,
				kind:            coopKindMatchingFocusedFrame,
				minimumSize:     minimumSize,
				inclusionReason: "matches moving span",
			})
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: matches moving span", candidate.ID))
			continue
		}

		if coopIsSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance) &&
			coopTouchesOldMovingEdge(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance, gapSize) {
			adjacent = append(adjacent, coopAffectedWindow{
				candidate:       candidate,
				layoutFrame:     strictLayoutFrame,
				role:            coopRoleAdjacent,
				kind:            coopKindAdjacent,
				minimumSize:     minimumSize,
				inclusionReason: "touches shared edge",
			})
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: touches shared edge", candidate.ID))
			continue
		}

		captured, ok := coopCapturedWindow(candidate, discoveryFocusedFrame, newFocusedFrame, screenFrame,
			movedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize, minimumSize)
		if !ok {
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: no shared edge, boundary crossing, or capture-tolerance match", candidate.ID))
			continue
		}

		switch captured.role {
		case coopRoleMatchingFocusedFrame:
			matchingFocusedFrame = append(matchingFocusedFrame, captured)
		case coopRoleMatchingMovingSpan:
			matchingMovingSpan = append(matchingMovingSpan, captured)
		case coopRoleAdjacent:
			adjacent = append(adjacent, captured)
		}
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: %s", candidate.ID, captured.inclusionReason))
	}

	windows := make([]coopAffectedWindow, 0, len(matchingFocusedFrame)+len(matchingMovingSpan)+len(adjacent))
	windows = append(windows, matchingFocusedFrame...)
	windows = append(windows, matchingMovingSpan...)
	windows = append(windows, adjacent...)
	return windows, debugLog
}

// coopCapturedWindow ports CooperativeCornerResize.capturedWindow: a candidate
// that is not an exact or touching match is still captured when it is within
// capture tolerance of the moving edge, or when it crosses the boundary.
func coopCapturedWindow(candidate coopCandidate, discoveryFocusedFrame, newFocusedFrame, screenFrame Rect,
	movedEdge coopMovedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize float64,
	minimumSize coopSize) (coopAffectedWindow, bool) {
	perpendicularSupported := coopIsSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame,
		movedEdge, perpendicularCaptureTolerance)
	perpendicularOverlaps := coopPerpendicularOverlap(candidate.Frame, discoveryFocusedFrame, movedEdge) > 0

	touchesDiscoveryEdge := coopTouchesOldMovingEdge(candidate.Frame, discoveryFocusedFrame, movedEdge,
		captureTolerance, gapSize)
	touchesTargetEdge := coopTouchesOldMovingEdge(candidate.Frame, newFocusedFrame, movedEdge,
		captureTolerance, gapSize)
	crossesDiscoveryBoundary := coopCrossesSharedBoundary(candidate.Frame,
		coopEdgeCoordinate(discoveryFocusedFrame, movedEdge), movedEdge, gapSize)
	crossesTargetBoundary := coopCrossesSharedBoundary(candidate.Frame,
		coopEdgeCoordinate(newFocusedFrame, movedEdge), movedEdge, gapSize)
	overlapsTargetBoundary := coopOverlapsBoundaryBand(candidate.Frame,
		coopEdgeCoordinate(newFocusedFrame, movedEdge), coopAxisForEdge(movedEdge), captureTolerance)

	edgeCapture := perpendicularSupported &&
		(touchesDiscoveryEdge || touchesTargetEdge ||
			(newFocusedFrame.intersects(candidate.Frame) && overlapsTargetBoundary))
	boundaryCapture := perpendicularOverlaps && (crossesDiscoveryBoundary || crossesTargetBoundary)
	if !(edgeCapture || boundaryCapture) {
		return coopAffectedWindow{}, false
	}

	assignment := coopNearestRole(candidate.Frame, newFocusedFrame, screenFrame, movedEdge, gapSize)
	layoutFrame := coopNormalizedCapturedFrame(candidate.Frame, discoveryFocusedFrame, screenFrame, movedEdge,
		assignment, perpendicularCaptureTolerance, gapSize)

	var reasonParts []string
	if touchesDiscoveryEdge {
		reasonParts = append(reasonParts, "capture-tolerance shared edge")
	}
	if touchesTargetEdge {
		reasonParts = append(reasonParts, "capture-tolerance target edge")
	}
	if crossesDiscoveryBoundary || crossesTargetBoundary {
		reasonParts = append(reasonParts, "boundary crossing")
	}
	if overlapsTargetBoundary {
		reasonParts = append(reasonParts, "target-boundary overlap")
	}
	reasonParts = append(reasonParts, fmt.Sprintf("nearest-region %s", assignment))

	kind := coopKindMatchingFocusedFrame
	if assignment == coopRoleAdjacent {
		kind = coopKindAdjacent
	}
	return coopAffectedWindow{
		candidate:       candidate,
		layoutFrame:     layoutFrame,
		role:            assignment,
		kind:            kind,
		minimumSize:     minimumSize,
		inclusionReason: strings.Join(reasonParts, ", "),
	}, true
}

// coopNearestRole ports CooperativeCornerResize.nearestRole: whether a
// captured candidate sits mainly on the focused window's side (matching the
// moving span) or on the far side of the shared edge (adjacent).
func coopNearestRole(candidate, focusedFrame, screenFrame Rect, movedEdge coopMovedEdge, gapSize float64) coopRole {
	axis := coopAxisForEdge(movedEdge)
	boundary := coopEdgeCoordinate(focusedFrame, movedEdge)
	var sameInterval, adjacentInterval coopInterval
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		sameInterval = coopInterval{coopAxisMin(focusedFrame, axis), boundary}
		adjacentInterval = coopInterval{boundary + gapSize, coopAxisMax(screenFrame, axis)}
	case coopEdgeLeft, coopEdgeBottom:
		sameInterval = coopInterval{boundary, coopAxisMax(focusedFrame, axis)}
		adjacentInterval = coopInterval{coopAxisMin(screenFrame, axis), boundary - gapSize}
	}

	candidateInterval := coopInterval{coopAxisMin(candidate, axis), coopAxisMax(candidate, axis)}
	sameOverlap := coopIntervalOverlap(candidateInterval, sameInterval)
	adjacentOverlap := coopIntervalOverlap(candidateInterval, adjacentInterval)

	if math.Abs(adjacentOverlap-sameOverlap) > 0.001 {
		if adjacentOverlap > sameOverlap {
			return coopRoleAdjacent
		}
		return coopRoleMatchingMovingSpan
	}

	center := (candidateInterval.lo + candidateInterval.hi) / 2.0
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		if center >= boundary {
			return coopRoleAdjacent
		}
		return coopRoleMatchingMovingSpan
	default:
		if center <= boundary {
			return coopRoleAdjacent
		}
		return coopRoleMatchingMovingSpan
	}
}

// coopCrossesSharedBoundary ports CooperativeCornerResize.crossesSharedBoundary.
func coopCrossesSharedBoundary(candidate Rect, boundary float64, movedEdge coopMovedEdge, gapSize float64) bool {
	axis := coopAxisForEdge(movedEdge)
	candidateMin := coopAxisMin(candidate, axis)
	candidateMax := coopAxisMax(candidate, axis)
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return candidateMin < boundary+gapSize && candidateMax > boundary
	default:
		return candidateMin < boundary && candidateMax > boundary-gapSize
	}
}

// coopOverlapsBoundaryBand ports CooperativeCornerResize.overlapsBoundaryBand.
func coopOverlapsBoundaryBand(candidate Rect, boundary float64, axis int, tolerance float64) bool {
	return coopAxisMin(candidate, axis) <= boundary+tolerance &&
		coopAxisMax(candidate, axis) >= boundary-tolerance
}

// coopPerpendicularOverlap ports CooperativeCornerResize.perpendicularOverlap.
func coopPerpendicularOverlap(candidate, focused Rect, movedEdge coopMovedEdge) float64 {
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return coopIntervalOverlap(coopInterval{candidate.stdMinY(), candidate.stdMaxY()},
			coopInterval{focused.stdMinY(), focused.stdMaxY()})
	default:
		return coopIntervalOverlap(coopInterval{candidate.stdMinX(), candidate.stdMaxX()},
			coopInterval{focused.stdMinX(), focused.stdMaxX()})
	}
}

// coopInterval is a closed range on one axis, used for the interval helpers.
type coopInterval struct{ lo, hi float64 }

// coopIntervalOverlap ports CooperativeCornerResize.intervalOverlap.
func coopIntervalOverlap(lhs, rhs coopInterval) float64 {
	return math.Max(0, math.Min(lhs.hi, rhs.hi)-math.Max(lhs.lo, rhs.lo))
}

// coopNormalizedCapturedFrame ports CooperativeCornerResize.normalizedCapturedFrame.
// Only an adjacent capture is extended to the outer edge of the visible frame,
// inset by the gap.
func coopNormalizedCapturedFrame(candidate, focusedFrame, screenFrame Rect, movedEdge coopMovedEdge,
	role coopRole, tolerance, gapSize float64) Rect {
	result := coopNormalizedFullSpanFrame(candidate, focusedFrame, movedEdge, tolerance)
	if role != coopRoleAdjacent {
		return result
	}

	switch movedEdge {
	case coopEdgeRight:
		result.Width = coopOuterMax(candidate.stdMaxX(), screenFrame.stdMinX(), screenFrame.stdMaxX(), gapSize) - result.stdMinX()
	case coopEdgeLeft:
		oldMaxX := result.stdMaxX()
		result.X = coopOuterMin(candidate.stdMinX(), screenFrame.stdMinX(), screenFrame.stdMaxX(), gapSize)
		result.Width = oldMaxX - result.stdMinX()
	case coopEdgeTop:
		result.Height = coopOuterMax(candidate.stdMaxY(), screenFrame.stdMinY(), screenFrame.stdMaxY(), gapSize) - result.stdMinY()
	case coopEdgeBottom:
		oldMaxY := result.stdMaxY()
		result.Y = coopOuterMin(candidate.stdMinY(), screenFrame.stdMinY(), screenFrame.stdMaxY(), gapSize)
		result.Height = oldMaxY - result.stdMinY()
	}
	return result
}

// coopOuterMin ports CooperativeCornerResize.outerMin: the visible edge or the
// gap-inset edge, whichever the candidate's minimum is nearer to. The gap is
// clamped to half the visible span.
func coopOuterMin(candidateMin, screenMin, screenMax, gapSize float64) float64 {
	resolvedGapSize := math.Max(0, math.Min(gapSize, (screenMax-screenMin)/2.0))
	if !(resolvedGapSize > 0) {
		return screenMin
	}
	gapMin := screenMin + resolvedGapSize
	if math.Abs(candidateMin-screenMin) < math.Abs(candidateMin-gapMin) {
		return screenMin
	}
	return gapMin
}

// coopOuterMax ports CooperativeCornerResize.outerMax, the mirror of coopOuterMin.
func coopOuterMax(candidateMax, screenMin, screenMax, gapSize float64) float64 {
	resolvedGapSize := math.Max(0, math.Min(gapSize, (screenMax-screenMin)/2.0))
	if !(resolvedGapSize > 0) {
		return screenMax
	}
	gapMax := screenMax - resolvedGapSize
	if math.Abs(candidateMax-screenMax) < math.Abs(candidateMax-gapMax) {
		return screenMax
	}
	return gapMax
}

// coopMatchesOuterMin ports CooperativeCornerResize.matchesOuterMin.
func coopMatchesOuterMin(value float64, screenFrame Rect, axis int, tolerance, gapSize float64) bool {
	screenMin := coopAxisMin(screenFrame, axis)
	return math.Abs(value-screenMin) <= tolerance || math.Abs(value-(screenMin+gapSize)) <= tolerance
}

// coopMatchesOuterMax ports CooperativeCornerResize.matchesOuterMax.
func coopMatchesOuterMax(value float64, screenFrame Rect, axis int, tolerance, gapSize float64) bool {
	screenMax := coopAxisMax(screenFrame, axis)
	return math.Abs(value-screenMax) <= tolerance || math.Abs(value-(screenMax-gapSize)) <= tolerance
}

// --- Constraints ----------------------------------------------------------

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

// --- Frames ---------------------------------------------------------------

// coopProposedFrameForAffectedWindow ports CooperativeCornerResize.proposedFrameForAffectedWindow.
// It is for diagnostics only; the proposed frame is not rounded or clamped.
func coopProposedFrameForAffectedWindow(aw coopAffectedWindow, desiredEdge float64, movedEdge coopMovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	return coopFrameForAffectedWindow(aw, desiredEdge, movedEdge, axis, newFocusedFrame, screenFrame, gapSize)
}

// coopClampedFrameForAffectedWindow ports CooperativeCornerResize.clampedFrameForAffectedWindow.
func coopClampedFrameForAffectedWindow(aw coopAffectedWindow, clampedEdge float64, movedEdge coopMovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	return roundedFrameInsideVisibleFrame(
		coopFrameForAffectedWindow(aw, clampedEdge, movedEdge, axis, newFocusedFrame, screenFrame, gapSize),
		screenFrame)
}

// coopFrameForAffectedWindow ports CooperativeCornerResize.frameForAffectedWindow:
// the frame an affected window takes when the shared edge is at edge.
func coopFrameForAffectedWindow(aw coopAffectedWindow, edge float64, movedEdge coopMovedEdge, axis int,
	newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	switch aw.role {
	case coopRoleMatchingFocusedFrame:
		return coopFrameWithMinimumSize(
			coopSameSideFrame(newFocusedFrame, movedEdge, axis, edge, newFocusedFrame, screenFrame),
			aw.minimumSize, axis, screenFrame)
	case coopRoleMatchingMovingSpan:
		return coopFrameWithMinimumSize(
			coopSameSideFrame(aw.layoutFrame, movedEdge, axis, edge, newFocusedFrame, screenFrame),
			aw.minimumSize, axis, screenFrame)
	default:
		return coopFrameWithMinimumSize(
			coopAdjacentFrame(aw.layoutFrame, movedEdge, axis, edge, screenFrame, gapSize),
			aw.minimumSize, axis, screenFrame)
	}
}

// coopSameSideFrame ports CooperativeCornerResize.sameSideFrame: the base frame
// extended from the focused window's fixed edge to edge.
func coopSameSideFrame(baseFrame Rect, movedEdge coopMovedEdge, axis int, edge float64,
	newFocusedFrame, screenFrame Rect) Rect {
	visibleMin := coopAxisMin(screenFrame, axis)
	visibleMax := coopAxisMax(screenFrame, axis)
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		fixedMin := coopClamp(coopAxisMin(newFocusedFrame, axis), visibleMin, visibleMax)
		return coopFrame(baseFrame, axis, fixedMin, edge, screenFrame)
	default:
		fixedMax := coopClamp(coopAxisMax(newFocusedFrame, axis), visibleMin, visibleMax)
		return coopFrame(baseFrame, axis, edge, fixedMax, screenFrame)
	}
}

// coopAdjacentFrame ports CooperativeCornerResize.adjacentFrame: the base frame
// running from the shared edge, past the gap, to the outer edge.
func coopAdjacentFrame(baseFrame Rect, movedEdge coopMovedEdge, axis int, edge float64, screenFrame Rect,
	gapSize float64) Rect {
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		outerMax := math.Min(coopAxisMax(baseFrame, axis), coopAxisMax(screenFrame, axis))
		return coopFrame(baseFrame, axis, edge+gapSize, outerMax, screenFrame)
	default:
		outerMin := math.Max(coopAxisMin(baseFrame, axis), coopAxisMin(screenFrame, axis))
		return coopFrame(baseFrame, axis, outerMin, edge-gapSize, screenFrame)
	}
}

// coopFrame ports CooperativeCornerResize.frame: sets the span on axis from min
// to max (ordered), keeping the perpendicular span clipped to the visible frame.
func coopFrame(baseFrame Rect, axis int, min, max float64, visibleFrame Rect) Rect {
	rect := baseFrame
	orderedMin := math.Min(min, max)
	orderedMax := math.Max(min, max)
	if axis == cornerCycleExpansionHorizontal {
		perpMin := math.Max(baseFrame.stdMinY(), visibleFrame.stdMinY())
		perpMax := math.Min(baseFrame.stdMaxY(), visibleFrame.stdMaxY())
		rect.X = orderedMin
		rect.Width = orderedMax - orderedMin
		rect.Y = perpMin
		rect.Height = math.Max(0, perpMax-perpMin)
	} else {
		perpMin := math.Max(baseFrame.stdMinX(), visibleFrame.stdMinX())
		perpMax := math.Min(baseFrame.stdMaxX(), visibleFrame.stdMaxX())
		rect.X = perpMin
		rect.Width = math.Max(0, perpMax-perpMin)
		rect.Y = orderedMin
		rect.Height = orderedMax - orderedMin
	}
	return rect
}

// roundedFrameInsideVisibleFrame ports CooperativeCornerResize.roundedFrameInsideVisibleFrame.
// It rounds every value to whole points and crops the frame to the visible frame.
func roundedFrameInsideVisibleFrame(frame, visibleFrame Rect) Rect {
	rect := Rect{math.Round(frame.X), math.Round(frame.Y), math.Round(frame.Width), math.Round(frame.Height)}

	if rect.stdMinX() < visibleFrame.stdMinX() {
		delta := visibleFrame.stdMinX() - rect.stdMinX()
		rect.X += delta
		rect.Width = math.Max(0, rect.Width-delta)
	}
	if rect.stdMinY() < visibleFrame.stdMinY() {
		delta := visibleFrame.stdMinY() - rect.stdMinY()
		rect.Y += delta
		rect.Height = math.Max(0, rect.Height-delta)
	}
	if rect.stdMaxX() > visibleFrame.stdMaxX() {
		rect.Width = math.Max(0, visibleFrame.stdMaxX()-rect.stdMinX())
	}
	if rect.stdMaxY() > visibleFrame.stdMaxY() {
		rect.Height = math.Max(0, visibleFrame.stdMaxY()-rect.stdMinY())
	}
	return rect
}

// coopFrameWithMinimumSize ports CooperativeCornerResize.frameWithMinimumSize.
// Along the resize axis it enforces the minimum on the perpendicular dimension,
// as upstream does, growing the frame and keeping it on the visible frame.
func coopFrameWithMinimumSize(frame Rect, minimumSize coopSize, resizeAxis int, visibleFrame Rect) Rect {
	rect := frame
	if resizeAxis == cornerCycleExpansionHorizontal {
		if rect.Height < minimumSize.Height {
			rect.Height = math.Min(minimumSize.Height, visibleFrame.Height)
			if rect.stdMaxY() > visibleFrame.stdMaxY() {
				rect.Y = visibleFrame.stdMaxY() - rect.Height
			}
			if rect.stdMinY() < visibleFrame.stdMinY() {
				rect.Y = visibleFrame.stdMinY()
			}
		}
	} else {
		if rect.Width < minimumSize.Width {
			rect.Width = math.Min(minimumSize.Width, visibleFrame.Width)
			if rect.stdMaxX() > visibleFrame.stdMaxX() {
				rect.X = visibleFrame.stdMaxX() - rect.Width
			}
			if rect.stdMinX() < visibleFrame.stdMinX() {
				rect.X = visibleFrame.stdMinX()
			}
		}
	}
	return rect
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

// coopFrameNeedsCorrection ports CooperativeCornerResize.frameNeedsCorrection.
// A null actual frame never needs correction. An actual frame outside the screen
// (within tolerance) does, as does any edge or size differing from the plan by
// more than the tolerance.
func coopFrameNeedsCorrection(plannedFrame, actualFrame, screenFrame Rect, tolerance float64) bool {
	if actualFrame.isNull() {
		return false
	}
	if !screenFrame.insetBy(-tolerance, -tolerance).contains(actualFrame) {
		return true
	}
	return math.Abs(plannedFrame.stdMinX()-actualFrame.stdMinX()) > tolerance ||
		math.Abs(plannedFrame.stdMinY()-actualFrame.stdMinY()) > tolerance ||
		math.Abs(plannedFrame.Width-actualFrame.Width) > tolerance ||
		math.Abs(plannedFrame.Height-actualFrame.Height) > tolerance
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

// --- Edges, axes and small helpers ----------------------------------------

// coopEdgeCoordinate ports CooperativeCornerResize.edgeCoordinate. The top edge
// is maxY and the bottom edge is minY, in the upward-growing space described above.
func coopEdgeCoordinate(frame Rect, edge coopMovedEdge) float64 {
	switch edge {
	case coopEdgeLeft:
		return frame.stdMinX()
	case coopEdgeRight:
		return frame.stdMaxX()
	case coopEdgeTop:
		return frame.stdMaxY()
	default:
		return frame.stdMinY()
	}
}

// coopAxisMin ports CooperativeCornerResize.axisMin.
func coopAxisMin(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return frame.stdMinX()
	}
	return frame.stdMinY()
}

// coopAxisMax ports CooperativeCornerResize.axisMax.
func coopAxisMax(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return frame.stdMaxX()
	}
	return frame.stdMaxY()
}

// coopAxisSize ports CooperativeCornerResize.axisSize.
func coopAxisSize(size coopSize, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return size.Width
	}
	return size.Height
}

// coopAxisSizeName ports CooperativeCornerResize.axisSizeName.
func coopAxisSizeName(axis int) string {
	if axis == cornerCycleExpansionHorizontal {
		return "width"
	}
	return "height"
}

// coopAxisForEdge ports CooperativeCornerResize.axis(for:): left and right
// edges move along the horizontal axis, top and bottom along the vertical.
func coopAxisForEdge(edge coopMovedEdge) int {
	switch edge {
	case coopEdgeLeft, coopEdgeRight:
		return cornerCycleExpansionHorizontal
	default:
		return cornerCycleExpansionVertical
	}
}

// coopPerpendicularAxis ports CooperativeCornerResize.perpendicularAxis.
func coopPerpendicularAxis(axis int) int {
	if axis == cornerCycleExpansionHorizontal {
		return cornerCycleExpansionVertical
	}
	return cornerCycleExpansionHorizontal
}

// coopClamp ports CooperativeCornerResize.clamp. Unlike the package's clamp, it
// keeps upstream's behavior for an inverted range: a value below lo gives lo,
// and any other value gives hi.
func coopClamp(value, lo, hi float64) float64 {
	if lo > hi {
		if value < lo {
			return lo
		}
		return hi
	}
	return math.Min(math.Max(value, lo), hi)
}

// coopNormalizedMinimumSize ports CooperativeCornerResize.normalizedMinimumSize:
// each dimension is at least one point.
func coopNormalizedMinimumSize(size coopSize) coopSize {
	return coopSize{Width: math.Max(1, size.Width), Height: math.Max(1, size.Height)}
}

// coopNormalizedFullSpanFrame ports CooperativeCornerResize.normalizedFullSpanFrame.
// A candidate that spans the focused window's perpendicular extent within
// tolerance is snapped to exactly that extent.
func coopNormalizedFullSpanFrame(candidate, focusedFrame Rect, movedEdge coopMovedEdge, tolerance float64) Rect {
	result := candidate
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		if math.Abs(candidate.stdMinY()-focusedFrame.stdMinY()) <= tolerance &&
			math.Abs(candidate.stdMaxY()-focusedFrame.stdMaxY()) <= tolerance {
			result.Y = focusedFrame.stdMinY()
			result.Height = focusedFrame.Height
		}
	default:
		if math.Abs(candidate.stdMinX()-focusedFrame.stdMinX()) <= tolerance &&
			math.Abs(candidate.stdMaxX()-focusedFrame.stdMaxX()) <= tolerance {
			result.X = focusedFrame.stdMinX()
			result.Width = focusedFrame.Width
		}
	}
	return result
}

// coopTouchesOldMovingEdge ports CooperativeCornerResize.touchesOldMovingEdge:
// the candidate sits across the focused window's moving edge, one gap away.
func coopTouchesOldMovingEdge(candidate, focused Rect, movedEdge coopMovedEdge, tolerance, gapSize float64) bool {
	switch movedEdge {
	case coopEdgeLeft:
		return math.Abs((focused.stdMinX()-candidate.stdMaxX())-gapSize) <= tolerance
	case coopEdgeRight:
		return math.Abs((candidate.stdMinX()-focused.stdMaxX())-gapSize) <= tolerance
	case coopEdgeBottom:
		return math.Abs((focused.stdMinY()-candidate.stdMaxY())-gapSize) <= tolerance
	default:
		return math.Abs((candidate.stdMinY()-focused.stdMaxY())-gapSize) <= tolerance
	}
}

// coopIsSupportedPerpendicularSpan ports CooperativeCornerResize.isSupportedPerpendicularSpan.
func coopIsSupportedPerpendicularSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return coopApproximatelyMatchesSpan(candidate.stdMinY(), candidate.stdMaxY(),
			focused.stdMinY(), focused.stdMaxY(), tolerance)
	default:
		return coopApproximatelyMatchesSpan(candidate.stdMinX(), candidate.stdMaxX(),
			focused.stdMinX(), focused.stdMaxX(), tolerance)
	}
}

// coopMatchesPerpendicularSpan ports CooperativeCornerResize.matchesPerpendicularSpan:
// the candidate's perpendicular extent equals the focused window's, within tolerance.
func coopMatchesPerpendicularSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return math.Abs(candidate.stdMinY()-focused.stdMinY()) <= tolerance &&
			math.Abs(candidate.stdMaxY()-focused.stdMaxY()) <= tolerance
	default:
		return math.Abs(candidate.stdMinX()-focused.stdMinX()) <= tolerance &&
			math.Abs(candidate.stdMaxX()-focused.stdMaxX()) <= tolerance
	}
}

// coopMatchesMovingSpan ports CooperativeCornerResize.matchesMovingSpan: the
// candidate's extent along the moved axis equals the focused window's.
func coopMatchesMovingSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return math.Abs(candidate.stdMinX()-focused.stdMinX()) <= tolerance &&
			math.Abs(candidate.stdMaxX()-focused.stdMaxX()) <= tolerance
	default:
		return math.Abs(candidate.stdMinY()-focused.stdMinY()) <= tolerance &&
			math.Abs(candidate.stdMaxY()-focused.stdMaxY()) <= tolerance
	}
}

// coopApproximatelyMatchesSpan ports CooperativeCornerResize.approximatelyMatchesSpan.
// A span matches when both ends match, or when it lies within the focused span,
// shares one of its ends, and is longer than the tolerance.
func coopApproximatelyMatchesSpan(candidateMin, candidateMax, focusedMin, focusedMax, tolerance float64) bool {
	fullMatch := math.Abs(candidateMin-focusedMin) <= tolerance && math.Abs(candidateMax-focusedMax) <= tolerance
	if fullMatch {
		return true
	}
	candidateIsWithinFocused := candidateMin >= focusedMin-tolerance && candidateMax <= focusedMax+tolerance
	sharesFocusedBoundary := math.Abs(candidateMin-focusedMin) <= tolerance || math.Abs(candidateMax-focusedMax) <= tolerance
	meaningfulSpan := candidateMax-candidateMin > tolerance
	return candidateIsWithinFocused && sharesFocusedBoundary && meaningfulSpan
}

// coopIsContainedInSameSideRegion ports CooperativeCornerResize.isContainedInSameSideRegion.
// Upstream does not call it; it is ported for parity with the Swift file.
func coopIsContainedInSameSideRegion(candidate, focused Rect, movedEdge coopMovedEdge, axis int, tolerance float64) bool {
	candidateMin := coopAxisMin(candidate, axis)
	candidateMax := coopAxisMax(candidate, axis)
	focusedMin := coopAxisMin(focused, axis)
	focusedMax := coopAxisMax(focused, axis)
	candidateIsWithinFocused := candidateMin >= focusedMin-tolerance && candidateMax <= focusedMax+tolerance
	if !candidateIsWithinFocused {
		return false
	}
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return math.Abs(candidateMin-focusedMin) <= tolerance
	default:
		return math.Abs(candidateMax-focusedMax) <= tolerance
	}
}

// coopApproximatelyMatchesFrame ports CooperativeCornerResize.approximatelyMatchesFrame.
func coopApproximatelyMatchesFrame(candidate, focused Rect, tolerance float64) bool {
	return math.Abs(candidate.stdMinX()-focused.stdMinX()) <= tolerance &&
		math.Abs(candidate.stdMaxX()-focused.stdMaxX()) <= tolerance &&
		math.Abs(candidate.stdMinY()-focused.stdMinY()) <= tolerance &&
		math.Abs(candidate.stdMaxY()-focused.stdMaxY()) <= tolerance
}

// coopSharesSameSideFixedEdge ports CooperativeCornerResize.sharesSameSideFixedEdge.
func coopSharesSameSideFixedEdge(candidate, focused Rect, movedEdge coopMovedEdge, axis int, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return math.Abs(coopAxisMin(candidate, axis)-coopAxisMin(focused, axis)) <= tolerance
	default:
		return math.Abs(coopAxisMax(candidate, axis)-coopAxisMax(focused, axis)) <= tolerance
	}
}

// coopObservedBoundaryFromAdjacentFrame ports CooperativeCornerResize.observedBoundaryFromAdjacentFrame:
// the shared edge a neighbor on the far side implies, if it reaches the outer edge.
func coopObservedBoundaryFromAdjacentFrame(candidate, screenFrame Rect, movedEdge coopMovedEdge, axis int,
	tolerance, gapSize float64) (float64, bool) {
	switch movedEdge {
	case coopEdgeRight:
		if !coopMatchesOuterMax(coopAxisMax(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMin(candidate, axis) - gapSize, true
	case coopEdgeLeft:
		if !coopMatchesOuterMin(coopAxisMin(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMax(candidate, axis) + gapSize, true
	case coopEdgeTop:
		if !coopMatchesOuterMax(coopAxisMax(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMin(candidate, axis) - gapSize, true
	default:
		if !coopMatchesOuterMin(coopAxisMin(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMax(candidate, axis) + gapSize, true
	}
}

// coopIsValidObservedBoundary ports CooperativeCornerResize.isValidObservedBoundary:
// the edge must lie inside the visible frame and on the moving side of the requested frame.
func coopIsValidObservedBoundary(edge float64, requestedFocusedFrame, screenFrame Rect, movedEdge coopMovedEdge,
	axis int, tolerance float64) bool {
	visibleMin := coopAxisMin(screenFrame, axis)
	visibleMax := coopAxisMax(screenFrame, axis)
	if !(edge > visibleMin+tolerance && edge < visibleMax-tolerance) {
		return false
	}
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return edge > coopAxisMin(requestedFocusedFrame, axis)+tolerance
	default:
		return edge < coopAxisMax(requestedFocusedFrame, axis)-tolerance
	}
}

// coopObservedCornerBoundary ports CooperativeCornerResize.observedCornerBoundary.
// Among the observed boundaries, a same-side window (priority 0) outranks an
// adjacent one (priority 1). Within a priority, upstream's comparator selects the
// boundary farthest from the requested edge, which is the most restrictive, and
// breaks a remaining tie by the smallest window ID. The comparator is applied
// in Swift's max(by:) order.
func coopObservedCornerBoundary(requestedFocusedFrame, screenFrame Rect, candidates []coopCandidate,
	axis int, movedEdge coopMovedEdge, desiredEdge, tolerance, gapSize float64) (coopObservedBoundary, bool) {
	var observed []coopObservedBoundary
	for _, candidate := range candidates {
		frame := candidate.Frame
		if frame.isNull() || !screenFrame.intersects(frame) ||
			!coopMatchesPerpendicularSpan(frame, requestedFocusedFrame, movedEdge, tolerance) {
			continue
		}

		if coopSharesSameSideFixedEdge(frame, requestedFocusedFrame, movedEdge, axis, tolerance) {
			edge := coopEdgeCoordinate(frame, movedEdge)
			if !coopIsValidObservedBoundary(edge, requestedFocusedFrame, screenFrame, movedEdge, axis, tolerance) {
				continue
			}
			observed = append(observed, coopObservedBoundary{
				edge:                      edge,
				priority:                  0,
				distanceFromRequestedEdge: math.Abs(edge - desiredEdge),
				id:                        candidate.ID,
			})
			continue
		}

		adjacentEdge, ok := coopObservedBoundaryFromAdjacentFrame(frame, screenFrame, movedEdge, axis, tolerance, gapSize)
		if !ok || !coopIsValidObservedBoundary(adjacentEdge, requestedFocusedFrame, screenFrame, movedEdge, axis, tolerance) {
			continue
		}
		observed = append(observed, coopObservedBoundary{
			edge:                      adjacentEdge,
			priority:                  1,
			distanceFromRequestedEdge: math.Abs(adjacentEdge - desiredEdge),
			id:                        candidate.ID,
		})
	}

	if len(observed) == 0 {
		return coopObservedBoundary{}, false
	}
	// Swift's max(by:) keeps the first element and replaces it only when the
	// current result orders before the next element.
	result := observed[0]
	for _, next := range observed[1:] {
		if coopObservedBoundaryLess(result, next) {
			result = next
		}
	}
	return result, true
}

// coopObservedBoundaryLess is the areInIncreasingOrder closure of
// CooperativeCornerResize.observedCornerBoundary.
func coopObservedBoundaryLess(lhs, rhs coopObservedBoundary) bool {
	if lhs.priority != rhs.priority {
		return lhs.priority > rhs.priority
	}
	if math.Abs(lhs.distanceFromRequestedEdge-rhs.distanceFromRequestedEdge) > 0.001 {
		return lhs.distanceFromRequestedEdge < rhs.distanceFromRequestedEdge
	}
	return lhs.id > rhs.id
}
