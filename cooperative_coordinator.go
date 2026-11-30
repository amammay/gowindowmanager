package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
)

// This file ports the runtime half of upstream Rectangle's
// CooperativeCornerResize/CooperativeResizeCoordinator.swift: finding the windows
// that cooperate in a move, writing their frames, recording their history, and
// tidying the layout a window leaves behind. The pure geometry and planning are
// in internal/coop (geometry.go and resize_plan.go, among its other files).
//
// This file holds the types and the planning of a move. The writes are in
// cooperative_placement.go, the cleanup in cooperative_cleanup.go and the session
// glue in cooperative_session.go.
//
// The runtime depends only on interfaces. The Accessibility windows come from a
// coopWindowSource and a coopElement, and the session history is written through
// the session glue in cooperative_session.go, which performWindow calls. Tests
// substitute fakes for both.
//
// Coordinate spaces follow upstream. The planner works in y-up Cocoa space, so
// window frames and display visible frames are flipped with coop.Flip (primaryTop
// is the primary display's height) on the way in, and flipped back before a write
// or a history record. History frames are top-left, as the rest of the session
// stores them.
//
// Deviations from upstream are listed on the functions that make them.

// coopLayoutTolerance is the layoutTolerance upstream passes the coordinator.
const coopLayoutTolerance = 4

// coopElement is an Accessibility window the cooperative coordinator reads and
// writes. The historyWindow methods serve the session's history, as Same and
// Close do for every tracked window.
type coopElement interface {
	historyWindow
	// freshFrame reads the window's frame now, in top-left coordinates.
	freshFrame() (Rect, bool)
	// writeFrame sets the window's frame in upstream's setFrame order: size, then
	// position and size. It is not verified.
	writeFrame(frame Rect) error
	// windowID is the CGWindowID of the window, false when none is vended.
	windowID() (uint32, bool)
	// traits reports whether the window can be resized, its minimum size and
	// whether it is a system dialog.
	traits() coop.WindowTraits
}

// coopLiveWindow is one enumerated window. Frame is the top-left frame when the
// enumeration read it. Window is the handle the caller owns and releases unless a
// history state takes it over.
type coopLiveWindow struct {
	ID          uint32
	Frame       Rect
	Resizable   bool
	MinimumSize *coop.Size
	Window      coopElement
}

// coopWindowSource enumerates every eligible window of the running applications.
// It is the native enumeration in production. Upstream's Candidates filter is
// applied by the runtime, not here.
type coopWindowSource interface {
	Windows() ([]coopLiveWindow, error)
}

// coopHistoryUpdate is CooperativeHistoryUpdate: whether a write advances the
// window's action count, keeps it, or records nothing.
type coopHistoryUpdate int

const (
	coopHistoryNone coopHistoryUpdate = iota
	coopHistoryAdvance
	coopHistoryPreserve
)

// coopLastAction is the window's last recorded action, as upstream's
// RectangleAction has it, without the rect the caller already compares. It is nil
// when the window has no action or moved since its last one.
type coopLastAction struct {
	action string
	count  int
}

// coopMoveRequest is WindowMoveRequest in this repo's terms. current, target and
// screen are in y-up space. focused is the window being moved, and focusedID its
// CGWindowID, or 0 when none is vended, which turns cooperation off.
type coopMoveRequest struct {
	focused              coopElement
	focusedID            uint32
	focusedFixed         bool
	focusedMinimum       *coop.Size
	action               string
	source               coop.Source
	current              Rect
	target               Rect
	screen               Rect
	destinationIsCurrent bool
	last                 *coopLastAction
}

// coopRuntime holds what a move needs from the configuration and the display.
type coopRuntime struct {
	source      coopWindowSource
	cfg         coop.GeometryConfig
	switchSides bool
	primaryTop  float64
	minimum     coop.Size
}

// coopApplicationAdjustment is CooperativeCornerWindowAdjustment: a planned frame
// for one window, with the window to write it to.
type coopApplicationAdjustment struct {
	id       uint32
	window   coopElement
	newFrame Rect
	kind     coop.AdjustmentKind
}

// coopApplicationPlan is CooperativeCornerApplicationPlan. The frames are y-up.
type coopApplicationPlan struct {
	oldFocused, requested, focused, screen Rect
	candidates                             []coop.Candidate
	axis                                   int
	tolerance, captureTolerance            float64
	minimum                                coop.Size
	focusedMinimum                         *coop.Size
	gap                                    float64
	movedEdge                              coop.MovedEdge
	action                                 string
	discovery                              Rect
	description                            string
	adjustments                            []coopApplicationAdjustment
}

// coopNeighbourRecord is one history update for a window other than the focused
// one. frame is the window's top-left frame after its write, and restore the frame
// it had before the move, which a new history state keeps as its restore frame.
type coopNeighbourRecord struct {
	window  coopElement
	frame   Rect
	restore Rect
	action  string
	advance bool
}

// coopMove is one window move under cooperative corner resize. plan is nil when
// the window moves alone. The cleanup of the layout the window left still runs
// after such a move, as upstream's cleanUp does.
type coopMove struct {
	rt       *coopRuntime
	req      coopMoveRequest
	plan     *coopApplicationPlan
	achieved bool
	// screenTL is the visible frame of the destination display, top-left.
	screenTL Rect
	// live holds every enumerated handle. The caller releases each one that no
	// history state took over.
	live       []coopLiveWindow
	liveFrames map[uint32]Rect
	records    []coopNeighbourRecord
}

// flip converts between top-left and y-up frames. It is its own inverse.
func (r *coopRuntime) flip(f Rect) Rect { return Rect(coop.Flip(coop.Rect(f), r.primaryTop)) }

// windowsOn enumerates the windows and keeps those upstream's Candidates filter
// keeps: an identified, resizable window with a readable frame that intersects
// screen (top-left). The focused window is among them, as in upstream's cleanup.
// The native enumeration applies upstream's isWindow, minimized, full-screen and
// hidden checks. A window whose CGWindowID is unavailable arrives with a derived
// stand-in identifier, as upstream's getWindowId chain gives it; an ID of 0 is skipped.
func (m *coopMove) windowsOn(screen Rect) []coopLiveWindow {
	all, err := m.rt.source.Windows()
	if err != nil {
		return nil
	}
	m.live = append(m.live, all...)
	seen := map[uint32]bool{}
	var out []coopLiveWindow
	for _, w := range all {
		if w.ID == 0 || !w.Resizable || w.Frame.IsNull() || !screen.Intersects(w.Frame) || seen[w.ID] {
			continue
		}
		seen[w.ID] = true
		if _, ok := m.liveFrames[w.ID]; !ok {
			m.liveFrames[w.ID] = w.Frame
		}
		out = append(out, w)
	}
	return out
}

// candidate is a live window as the planner takes it, in y-up space.
func (r *coopRuntime) candidate(w coopLiveWindow) coop.Candidate {
	return coop.Candidate{ID: w.ID, Frame: coop.Rect(r.flip(w.Frame)), MinimumSize: w.MinimumSize}
}

// neighbours splits enumerated windows into the planner's candidates, with their
// handles by identifier, and the focused window, nil when it was not enumerated.
func (r *coopRuntime) neighbours(live []coopLiveWindow, focusedID uint32) (candidates []coop.Candidate,
	byID map[uint32]coopElement, focused *coopLiveWindow) {
	byID = map[uint32]coopElement{}
	for i, w := range live {
		if w.ID == focusedID {
			focused = &live[i]
			continue
		}
		candidates = append(candidates, r.candidate(w))
		byID[w.ID] = w.Window
	}
	return candidates, byID, focused
}

// freshYUp reads a window's frame now, in y-up space. A window whose frame cannot
// be read has a null frame, which the planner treats as unknown, as upstream's
// element.frame does.
func (m *coopMove) freshYUp(w coopElement) Rect {
	f, ok := w.freshFrame()
	if !ok {
		return coopNullRect()
	}
	return m.rt.flip(f)
}

// moveGeometry is the axis, moved edge and tolerances that plan a move of one
// action on one screen. All of them follow from the action and the screen alone.
type moveGeometry struct {
	axis             int
	movedEdge        coop.MovedEdge
	gap              float64
	tolerance        float64
	captureTolerance float64
}

// geometryFor reads the geometry of action on screen, given in y-up space. ok is
// false when the action has no axis or no moved edge, so there is nothing to plan.
func (r *coopRuntime) geometryFor(action string, screen Rect) (moveGeometry, bool) {
	axis, ok := coop.AxisFor(action, r.cfg, coop.Rect(screen))
	if !ok {
		return moveGeometry{}, false
	}
	movedEdge, ok := coop.MovedEdgeFor(action, axis)
	if !ok {
		return moveGeometry{}, false
	}
	gap := r.cfg.GapSize
	return moveGeometry{
		axis:             axis,
		movedEdge:        movedEdge,
		gap:              gap,
		tolerance:        coop.DetectionTolerance(coop.Rect(screen), gap),
		captureTolerance: coop.CaptureTolerance(coop.Rect(screen), axis),
	}, true
}

// planOptions are the planner options for a plan on this geometry. The planner
// receives pointers to copies, so it cannot change the geometry.
func (g moveGeometry) planOptions(focusedMinimum *coop.Size, discovery Rect, description string) coop.PlanOptions {
	captureTolerance := g.captureTolerance
	movedEdge := g.movedEdge
	return coop.PlanOptions{
		FocusedMinimumSize:      focusedMinimum,
		GapSize:                 g.gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &movedEdge,
		CandidateDiscoveryFrame: coopRectPtr(discovery),
		ActionDescription:       description,
	}
}

// beginMove starts a move, planning for other windows to cooperate in it where
// they can. It ports CooperativeResizeCoordinator.beginMove together with its
// cooperativeCornerResizePlan, and it returns the move whether or not a plan was
// made, so that cleanUp can run after either.
//
// The phases are: gate the move, read its geometry, decide whether it is a resize
// or a move, enumerate the neighbours, choose the frames to plan toward, plan, and
// keep the planned windows.
//
// Deviation: upstream's sideSplitRecordingFrame from a cycle look-ahead is not
// kept. It only shapes the initial rect of an animated placement, and animations
// are not ported; the split is recorded from the achieved frame.
func (r *coopRuntime) beginMove(req coopMoveRequest) *coopMove {
	m := &coopMove{rt: r, req: req, liveFrames: map[uint32]Rect{}}
	if !coop.AllowsResize(req.source) || req.focusedID == 0 || req.focusedFixed || !req.destinationIsCurrent {
		return m
	}
	geo, ok := r.geometryFor(req.action, req.screen)
	if !ok {
		return m
	}
	isRepeated := req.last != nil && req.last.action == req.action
	if r.isSideSwitchRepeat(req, geo, isRepeated) {
		return m
	}
	description := "initial corner/side cooperative placement"
	if isRepeated {
		description = "repeated cooperative resize"
	}

	m.screenTL = r.flip(req.screen)
	candidates, byID, _ := r.neighbours(m.windowsOn(m.screenTL), req.focusedID)

	requested, discovery := r.plannedTargets(req, geo, candidates, isRepeated)
	plan := coop.Plan(coop.Rect(req.current), coop.Rect(requested), coop.Rect(req.screen), candidates, geo.axis, geo.tolerance, r.minimum,
		geo.planOptions(req.focusedMinimum, discovery, description))
	if plan == nil {
		return m
	}
	adjustments := adjustmentsFor(plan.Adjustments, byID)
	if len(adjustments) == 0 {
		return m
	}
	m.plan = &coopApplicationPlan{
		oldFocused:       req.current,
		requested:        requested,
		focused:          Rect(plan.FocusedFrame),
		screen:           req.screen,
		candidates:       candidates,
		axis:             geo.axis,
		tolerance:        geo.tolerance,
		captureTolerance: geo.captureTolerance,
		minimum:          r.minimum,
		focusedMinimum:   req.focusedMinimum,
		gap:              geo.gap,
		movedEdge:        geo.movedEdge,
		action:           req.action,
		discovery:        discovery,
		description:      description,
		adjustments:      adjustments,
	}
	m.achieved = !m.needsWrites(m.plan)
	return m
}

// isSideSwitchRepeat reports whether a repeated half action switched sides, which
// is a move rather than a resize. Only a runtime that switches sides on subsequent
// resizes treats it so.
func (r *coopRuntime) isSideSwitchRepeat(req coopMoveRequest, geo moveGeometry, isRepeated bool) bool {
	return isRepeated && !coop.IsCornerAction(req.action) && r.switchSides &&
		coop.IsSideSwitch(coop.Rect(req.current), coop.Rect(req.target), geo.axis, geo.tolerance)
}

// plannedTargets returns the frame the move is planned toward, and the frame the
// planner discovers cooperating windows from. A first corner placement resolves
// the boundary the target realizes against the candidates. A repeated move looks
// ahead to the cycle's next gapped frame, and discovers from the current frame.
func (r *coopRuntime) plannedTargets(req coopMoveRequest, geo moveGeometry, candidates []coop.Candidate, isRepeated bool) (requested, discovery Rect) {
	requested = req.target
	if !isRepeated && coop.IsCornerAction(req.action) {
		requested = Rect(coop.FocusedFrameResolvingRealizedCornerBoundary(coop.Rect(requested), coop.Rect(req.screen), candidates, geo.axis, geo.movedEdge, geo.tolerance, geo.gap))
	}
	if isRepeated {
		if look, ok := coop.CycleLookAheadTargetForMinimumRestrictedAdjacent(coop.LookAheadRequest{
			Config: r.cfg, Action: req.action, OldFocused: coop.Rect(req.current), Requested: coop.Rect(requested),
			Screen: coop.Rect(req.screen), Candidates: candidates, Axis: geo.axis, MovedEdge: geo.movedEdge, Tolerance: geo.tolerance,
		}); ok {
			requested = Rect(look.GappedFrame)
		}
	}
	discovery = requested
	if isRepeated {
		discovery = req.current
	}
	return requested, discovery
}
