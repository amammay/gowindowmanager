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
func cornerCyclePlacement(bounds Rect, action string, widthFraction float64) Rect {
	w := math.Floor(bounds.Width * widthFraction)
	h := math.Floor(bounds.Height * .5)
	x, y := bounds.X, bounds.Y
	if action == "top-right" || action == "bottom-right" {
		x = bounds.maxX() - w
	}
	if action == "bottom-left" || action == "bottom-right" {
		y = bounds.maxY() - h
	}
	return Rect{x, y, w, h}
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
		return Rect{bounds.maxX() - w, bounds.Y, w, bounds.Height}
	case "top-half":
		h := math.Floor(bounds.Height * fraction)
		return Rect{bounds.X, bounds.Y, bounds.Width, h}
	case "bottom-half":
		h := math.Floor(bounds.Height * fraction)
		return Rect{bounds.X, bounds.maxY() - h, bounds.Width, h}
	default:
		return window
	}
}

// planAcrossHalf plans a half action across the ordered displays. currentIndex
// is the window's display as an index into displays. Each placement uses the
// split of the display it lands on.
func planAcrossHalf(window Rect, displays []Display, currentIndex int, action string, mode SubsequentExecutionMode, ordering int, state *historyState, fractions []float64, env cycleEnv) (Rect, string) {
	ordered := OrderedDisplaysByX(displays, ordering)
	current := orderedDisplayIndex(displays, ordered, currentIndex)
	if action == "left-half" || action == "right-half" {
		if len(ordered) == 1 {
			if mode == SubsequentAcrossAndResize {
				return cycleHalfSize(window, ordered[current].Visible, action, state, fractions, env), action
			}
			return placeOnSplit(window, ordered[current].Visible, mustAction(action), env.split(ordered[current].Visible)), action
		}
		if mode == SubsequentAcrossAndResize && ((action == "left-half" && current == 0) || (action == "right-half" && current == len(ordered)-1)) {
			return cycleHalfSize(window, ordered[current].Visible, action, state, fractions, env), action
		}
		next := current + 1
		if action == "left-half" {
			next = current - 1
		}
		if next < 0 {
			next = len(ordered) - 1
		}
		if next >= len(ordered) {
			next = 0
		}
		opposite := oppositeHalf(action)
		return placeOnSplit(window, ordered[next].Visible, mustAction(opposite), env.split(ordered[next].Visible)), opposite
	}
	if action == "top-half" || action == "bottom-half" {
		above := action == "top-half"
		neighbor, ok := verticalNeighborIndex(ordered, current, above, mode == SubsequentAcrossMonitor)
		if ok {
			opposite := oppositeHalf(action)
			return placeOnSplit(window, ordered[neighbor].Visible, mustAction(opposite), env.split(ordered[neighbor].Visible)), opposite
		}
		if mode == SubsequentAcrossAndResize {
			return cycleHalfSize(window, ordered[current].Visible, action, state, fractions, env), action
		}
		return placeOnSplit(window, ordered[current].Visible, mustAction(action), env.split(ordered[current].Visible)), action
	}
	return window, action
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
	fraction, next := .5, -1
	if env.cooperative {
		fraction, next = cooperativeCycleStep(window, fractions, state.halfCycleIndex, true, sizeRect, cycleFrameMatch{})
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
		overlap := min(source.maxX(), f.maxX()) - max(source.X, f.X)
		if overlap <= 0 {
			continue
		}
		if above {
			dist := source.Y - f.maxY()
			c := candidate{i, dist, overlap, f.Y >= source.maxY()}
			if dist >= 0 {
				directional = append(directional, c)
			} else if c.opposite {
				opposites = append(opposites, c)
			}
		} else {
			dist := f.Y - source.maxY()
			c := candidate{i, dist, overlap, f.maxY() <= source.Y}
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
