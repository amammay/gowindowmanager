package main

import "math"

// Pure cycle and geometry helpers for the repeat modes performWindow applies:
// corner and half cycling, traversal across displays, and display neighbours.

func isCornerHalf(action string) bool {
	return action == "top-left" || action == "top-right" || action == "bottom-left" || action == "bottom-right"
}
func cornerPosition(action string) int {
	switch action {
	case "top-left":
		return 0
	case "top-right":
		return 1
	case "bottom-left":
		return 2
	case "bottom-right":
		return 3
	}
	return -1
}
func cornerAction(position int) string {
	return []string{"top-left", "top-right", "bottom-left", "bottom-right"}[position]
}
func isHalf(action string) bool {
	return action == "left-half" || action == "right-half" || action == "top-half" || action == "bottom-half"
}
func oppositeHalf(action string) string {
	switch action {
	case "left-half":
		return "right-half"
	case "right-half":
		return "left-half"
	case "top-half":
		return "bottom-half"
	case "bottom-half":
		return "top-half"
	}
	return ""
}
func cycleMonitorEligible(d ActionDefinition) bool {
	return d.kind != kindDisplayNext && d.kind != kindDisplayPrev && d.kind != kindDisplayIndex && d.kind != kindResize && d.kind != kindSpecified && d.kind != kindStackCycle && d.kind != kindTodo
}
func halfCyclePlacement(window, bounds Rect, action string, fraction float64) Rect {
	switch action {
	case "left-half":
		w := math.Floor(bounds.Width * fraction)
		return Rect{bounds.X, bounds.Y, w, bounds.Height}
	case "right-half":
		w := math.Floor(bounds.Width * fraction)
		return Rect{bounds.EndX() - w, bounds.Y, w, bounds.Height}
	case "top-half":
		h := math.Floor(bounds.Height * fraction)
		return Rect{bounds.X, bounds.Y, bounds.Width, h}
	case "bottom-half":
		h := math.Floor(bounds.Height * fraction)
		return Rect{bounds.X, bounds.EndY() - h, bounds.Width, h}
	default:
		return window
	}
}

// acrossHalfRequest is one planAcrossHalf call.
type acrossHalfRequest struct {
	// Window is the window's current frame.
	Window Rect
	// Displays are the usable displays, in their unordered form.
	Displays []Display
	// CurrentIndex is the window's display as an index into Displays.
	CurrentIndex int
	// Action is the half action being repeated.
	Action string
	// Mode is the repeat mode; across-and-resize cycles the size at a display edge.
	Mode SubsequentExecutionMode
	// Ordering orders the displays along the across-monitor ring.
	Ordering int
	// State holds the half cycle index that a size cycle advances.
	State *historyState
	// Fractions are the configured cycle fractions.
	Fractions []float64
	// Env supplies the split of each display and whether cooperative cycling is on.
	Env cycleEnv
}

// planAcrossHalf plans a half action across the ordered displays and returns the
// target frame and the action the window records on it. Each placement uses the
// split of the display it lands on.
func planAcrossHalf(q acrossHalfRequest) (Rect, string) {
	ordered := OrderedDisplaysByX(q.Displays, q.Ordering)
	current := orderedDisplayIndex(q.Displays, ordered, q.CurrentIndex)
	switch q.Action {
	case "left-half", "right-half":
		return planAcrossSideHalf(q, ordered, current)
	case "top-half", "bottom-half":
		return planAcrossVerticalHalf(q, ordered, current)
	}
	return q.Window, q.Action
}

// planAcrossSideHalf plans left-half or right-half across the ordered displays.
// A lone display stays put, and a size cycle takes over at the end of the ring
// in across-and-resize mode. Otherwise the half moves to the adjacent display,
// wrapping at both ends, and records the opposite side.
func planAcrossSideHalf(q acrossHalfRequest, ordered []Display, current int) (Rect, string) {
	if len(ordered) == 1 {
		if q.Mode == SubsequentAcrossAndResize {
			return cycleHalfSize(q.Window, ordered[current].Visible, q.Action, q.State, q.Fractions, q.Env), q.Action
		}
		return placeHalfOn(q, ordered[current].Visible, q.Action), q.Action
	}
	atRingEnd := (q.Action == "left-half" && current == 0) || (q.Action == "right-half" && current == len(ordered)-1)
	if q.Mode == SubsequentAcrossAndResize && atRingEnd {
		return cycleHalfSize(q.Window, ordered[current].Visible, q.Action, q.State, q.Fractions, q.Env), q.Action
	}
	next := current + 1
	if q.Action == "left-half" {
		next = current - 1
	}
	if next < 0 {
		next = len(ordered) - 1
	}
	if next >= len(ordered) {
		next = 0
	}
	opposite := oppositeHalf(q.Action)
	return placeHalfOn(q, ordered[next].Visible, opposite), opposite
}

// planAcrossVerticalHalf plans top-half or bottom-half. The half moves to the
// neighbor display above or below when there is one, and otherwise stays on the
// current display, or cycles its size in across-and-resize mode.
func planAcrossVerticalHalf(q acrossHalfRequest, ordered []Display, current int) (Rect, string) {
	above := q.Action == "top-half"
	neighbor, ok := verticalNeighborIndex(ordered, current, above, q.Mode == SubsequentAcrossMonitor)
	if ok {
		opposite := oppositeHalf(q.Action)
		return placeHalfOn(q, ordered[neighbor].Visible, opposite), opposite
	}
	if q.Mode == SubsequentAcrossAndResize {
		return cycleHalfSize(q.Window, ordered[current].Visible, q.Action, q.State, q.Fractions, q.Env), q.Action
	}
	return placeHalfOn(q, ordered[current].Visible, q.Action), q.Action
}

// placeHalfOn places the half action on bounds, using the split of that display.
func placeHalfOn(q acrossHalfRequest, bounds Rect, action string) Rect {
	return placeOnSplit(q.Window, bounds, mustAction(action), q.Env.split(bounds))
}

// planAcrossMove plans a repeated move-left or move-right across the displays,
// as upstream MoveLeftRightCalculation does. currentIndex is the window's display
// as an index into displays. It returns the destination as an index into
// OrderedDisplaysByX(displays, ordering), which wraps at both ends, and the
// opposite move the window records on that display. move-left goes to the
// previous display and records move-right; move-right goes to the next display
// and records move-left.
func planAcrossMove(displays []Display, currentIndex int, action string, ordering int) (int, string) {
	ordered := OrderedDisplaysByX(displays, ordering)
	if len(ordered) == 0 {
		return 0, oppositeMove(action)
	}
	current := orderedDisplayIndex(displays, ordered, currentIndex)
	if action == "move-left" {
		return (current - 1 + len(ordered)) % len(ordered), "move-right"
	}
	return (current + 1) % len(ordered), "move-left"
}

// oppositeMove is the move that undoes a directional move across displays.
func oppositeMove(action string) string {
	if action == "move-left" {
		return "move-right"
	}
	return "move-left"
}

func mustAction(name string) ActionDefinition { d, _ := LookupAction(name); return d }

// cycleHalfSize advances a half's cycle at a display edge. The cycled size
// comes from the stored index, or from the window's current frame when
// cooperative resize is on.
func cycleHalfSize(window, bounds Rect, action string, state *historyState, fractions []float64, env cycleEnv) Rect {
	split := env.split(bounds)
	sizeRect := func(f float64) Rect { return halfCycleRect(window, bounds, action, f, split) }
	var fraction float64
	var next int
	if env.cooperative {
		fraction, next = cooperativeCycleStep(window, cycleTable{fractions: fractions, last: state.halfCycleIndex, sizeRect: sizeRect}, true, cycleFrameMatch{})
	} else {
		fraction, next, _ = nextCycleSize(fractions, state.halfCycleIndex)
	}
	state.halfCycleIndex = next
	return halfCycleRect(window, bounds, action, fraction, split)
}

func verticalNeighborIndex(displays []Display, current int, above, wrap bool) (int, bool) {
	if current < 0 || current >= len(displays) {
		return 0, false
	}
	source := displays[current].Frame
	type candidate struct {
		index             int
		distance, overlap float64
		opposite          bool
	}
	var directional, opposites []candidate
	for i, d := range displays {
		if i == current {
			continue
		}
		f := d.Frame
		overlap := min(source.EndX(), f.EndX()) - max(source.X, f.X)
		if overlap <= 0 {
			continue
		}
		if above {
			dist := source.Y - f.EndY()
			c := candidate{i, dist, overlap, f.Y >= source.EndY()}
			if dist >= 0 {
				directional = append(directional, c)
			} else if c.opposite {
				opposites = append(opposites, c)
			}
		} else {
			dist := f.Y - source.EndY()
			c := candidate{i, dist, overlap, f.EndY() <= source.Y}
			if dist >= 0 {
				directional = append(directional, c)
			} else if c.opposite {
				opposites = append(opposites, c)
			}
		}
	}
	choose := func(candidates []candidate) (int, bool) {
		if len(candidates) == 0 {
			return 0, false
		}
		best := candidates[0]
		for _, c := range candidates[1:] {
			if c.distance < best.distance || (c.distance == best.distance && c.overlap > best.overlap) {
				best = c
			}
		}
		return best.index, true
	}
	if idx, ok := choose(directional); ok {
		return idx, true
	}
	if wrap {
		return choose(opposites)
	}
	return 0, false
}
