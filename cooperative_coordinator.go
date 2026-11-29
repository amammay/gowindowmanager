package main

// This file ports the runtime half of upstream Rectangle's
// CooperativeCornerResize/CooperativeResizeCoordinator.swift: finding the windows
// that cooperate in a move, writing their frames, recording their history, and
// tidying the layout a window leaves behind. The geometry is in
// cooperative_coordinator_geometry.go and cooperative_resize_plan.go.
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
// window frames and display visible frames are flipped with coopFlip (primaryTop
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
	traits() coopWindowTraits
}

// coopWindowTraits is what the coordinator reads from a window's Accessibility
// attributes. A nil minimumSize is a window that reports none.
type coopWindowTraits struct {
	resizable    bool
	minimumSize  *coopSize
	systemDialog bool
}

// coopLiveWindow is one enumerated window. Frame is the top-left frame when the
// enumeration read it. Window is the handle the caller owns and releases unless a
// history state takes it over.
type coopLiveWindow struct {
	ID          uint32
	Frame       Rect
	Resizable   bool
	MinimumSize *coopSize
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
	focusedMinimum       *coopSize
	action               string
	source               coopSource
	current              Rect
	target               Rect
	screen               Rect
	destinationIsCurrent bool
	last                 *coopLastAction
}

// coopRuntime holds what a move needs from the configuration and the display.
type coopRuntime struct {
	source      coopWindowSource
	cfg         coopGeometryConfig
	switchSides bool
	primaryTop  float64
	minimum     coopSize
}

// coopApplicationAdjustment is CooperativeCornerWindowAdjustment: a planned frame
// for one window, with the window to write it to.
type coopApplicationAdjustment struct {
	id       uint32
	window   coopElement
	newFrame Rect
	kind     coopAdjustmentKind
}

// coopApplicationPlan is CooperativeCornerApplicationPlan. The frames are y-up.
type coopApplicationPlan struct {
	oldFocused, requested, focused, screen Rect
	candidates                             []coopCandidate
	axis                                   int
	tolerance, captureTolerance            float64
	minimum                                coopSize
	focusedMinimum                         *coopSize
	gap                                    float64
	movedEdge                              coopMovedEdge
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
func (r *coopRuntime) flip(f Rect) Rect { return coopFlip(f, r.primaryTop) }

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
		if w.ID == 0 || !w.Resizable || w.Frame.isNull() || !screen.intersects(w.Frame) || seen[w.ID] {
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
func (r *coopRuntime) candidate(w coopLiveWindow) coopCandidate {
	return coopCandidate{ID: w.ID, Frame: r.flip(w.Frame), MinimumSize: w.MinimumSize}
}

// neighbours splits enumerated windows into the planner's candidates, with their
// handles by identifier, and the focused window, nil when it was not enumerated.
func (r *coopRuntime) neighbours(live []coopLiveWindow, focusedID uint32) (candidates []coopCandidate,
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

// beginMove starts a move, planning for other windows to cooperate in it where
// they can. It ports CooperativeResizeCoordinator.beginMove together with its
// cooperativeCornerResizePlan, and it returns the move whether or not a plan was
// made, so that cleanUp can run after either.
//
// Deviation: upstream's sideSplitRecordingFrame from a cycle look-ahead is not
// kept. It only shapes the initial rect of an animated placement, and animations
// are not ported; the split is recorded from the achieved frame.
func (r *coopRuntime) beginMove(req coopMoveRequest) *coopMove {
	m := &coopMove{rt: r, req: req, liveFrames: map[uint32]Rect{}}
	if !coopAllowsResize(req.source) || req.focusedID == 0 || req.focusedFixed || !req.destinationIsCurrent {
		return m
	}
	axis, ok := coopAxisFor(req.action, r.cfg, req.screen)
	if !ok {
		return m
	}
	movedEdge, ok := coopMovedEdgeFor(req.action, axis)
	if !ok {
		return m
	}
	gap := r.cfg.GapSize
	tolerance := coopDetectionTolerance(req.screen, gap)
	captureTolerance := coopCaptureTolerance(req.screen, axis)
	isRepeated := req.last != nil && req.last.action == req.action
	if isRepeated && !coopIsCornerAction(req.action) && r.switchSides &&
		coopIsSideSwitch(req.current, req.target, axis, tolerance) {
		// A repeated half action that switched sides is a move, not a resize.
		return m
	}
	description := "initial corner/side cooperative placement"
	if isRepeated {
		description = "repeated cooperative resize"
	}

	m.screenTL = r.flip(req.screen)
	candidates, byID, _ := r.neighbours(m.windowsOn(m.screenTL), req.focusedID)

	requested := req.target
	if !isRepeated && coopIsCornerAction(req.action) {
		requested = coopFocusedFrameResolvingRealizedCornerBoundary(requested, req.screen, candidates, axis, movedEdge, tolerance, gap)
	}
	if isRepeated {
		if look, ok := coopCycleLookAheadTargetForMinimumRestrictedAdjacent(r.cfg, req.action, req.current, requested,
			req.screen, candidates, axis, movedEdge, tolerance); ok {
			requested = look.gappedFrame
		}
	}
	discovery := requested
	if isRepeated {
		discovery = req.current
	}
	plan := coopPlan(req.current, requested, req.screen, candidates, axis, tolerance, r.minimum, coopPlanOptions{
		FocusedMinimumSize:      req.focusedMinimum,
		GapSize:                 gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &movedEdge,
		CandidateDiscoveryFrame: &discovery,
		ActionDescription:       description,
	})
	if plan == nil {
		return m
	}
	adjustments := adjustmentsFor(plan.Adjustments, byID)
	if len(adjustments) == 0 {
		return m
	}
	application := &coopApplicationPlan{
		oldFocused:       req.current,
		requested:        requested,
		focused:          plan.FocusedFrame,
		screen:           req.screen,
		candidates:       candidates,
		axis:             axis,
		tolerance:        tolerance,
		captureTolerance: captureTolerance,
		minimum:          r.minimum,
		focusedMinimum:   req.focusedMinimum,
		gap:              gap,
		movedEdge:        movedEdge,
		action:           req.action,
		discovery:        discovery,
		description:      description,
		adjustments:      adjustments,
	}
	m.plan = application
	m.achieved = !m.needsWrites(application)
	return m
}
