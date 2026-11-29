package main

import "fmt"

// Placement dispatch: resolving an action name against the displays and
// computing its rectangle on the chosen visible frame.

func Placement(window Rect, displays []Display, primary int, action string) (Rect, error) {
	return PlacementWithScreenOrdering(window, displays, primary, action, screenOrderingYThenMinX)
}

func PlacementWithScreenOrdering(window Rect, displays []Display, primary int, action string, ordering int) (Rect, error) {
	return placementWithScreenOrderingTolerance(window, displays, primary, action, ordering, displayMoveTolerance)
}

// placementWithScreenOrderingTolerance is PlacementWithScreenOrdering with the
// display-transfer edge tolerance supplied by the caller.
func placementWithScreenOrderingTolerance(window Rect, displays []Display, primary int, action string, ordering int, tolerance float64) (Rect, error) {
	return placementWithCurrentDisplay(window, displays, BestDisplay(window, displays, primary), action, ordering, tolerance)
}

// placementWithCurrentDisplay is placementWithScreenOrderingTolerance with the
// window's current display supplied as an index into displays, so callers can
// substitute another display (for example the one under the cursor).
func placementWithCurrentDisplay(window Rect, displays []Display, currentDisplay int, action string, ordering int, tolerance float64) (Rect, error) {
	return placementWithCurrentDisplaySplit(window, displays, currentDisplay, action, ordering, tolerance, fixedSplit(defaultSideSplit))
}

// placementWithCurrentDisplaySplit is placementWithCurrentDisplay with the
// half and basic-corner split ratios supplied by the caller for the display the
// placement lands on.
func placementWithCurrentDisplaySplit(window Rect, displays []Display, currentDisplay int, action string, ordering int, tolerance float64, split func(Rect) sideSplit) (Rect, error) {
	d, ok := LookupAction(action)
	if !ok {
		return Rect{}, fmt.Errorf("%w: %s", errUnknownAction, action)
	}
	if d.kind == kindMultiWindow {
		return Rect{}, fmt.Errorf("%s requires multi-window execution", d.Name)
	}
	if d.kind == kindStackCycle {
		return Rect{}, fmt.Errorf("%s requires stacked-window execution", d.Name)
	}
	if d.kind == kindTodo {
		return Rect{}, fmt.Errorf("%s requires Todo reflow execution", d.Name)
	}
	if len(displays) == 0 {
		return Rect{}, errNoDisplays
	}
	ordered := OrderedDisplaysByX(displays, ordering)
	current := orderedDisplayIndex(displays, ordered, currentDisplay)
	if d.kind == kindDisplayNext || d.kind == kindDisplayPrev || d.kind == kindDisplayIndex {
		return transferPlacementWithTolerance(window, ordered, current, d, tolerance)
	}
	return placeOnSplit(window, ordered[current].Visible, d, split(ordered[current].Visible)), nil
}

// placeOn places d on frame at the default even split.
func placeOn(window, frame Rect, d ActionDefinition) Rect {
	return placeOnSplit(window, frame, d, defaultSideSplit)
}

// placeOnSplit is placeOn with the split ratios used by the half actions and
// the four basic corners. Other actions do not depend on the ratios.
func placeOnSplit(window, frame Rect, d ActionDefinition, r sideSplit) Rect {
	switch d.kind {
	case kindMax:
		return frame
	case kindHalf:
		switch d.direction {
		case "left":
			return halfSplitRect(frame, 0, false, r)
		case "right":
			return halfSplitRect(frame, 1, false, r)
		case "top":
			return halfSplitRect(frame, 0, true, r)
		default:
			return halfSplitRect(frame, 1, true, r)
		}
	case kindCorner:
		if d.span == 0 {
			return cornerSplitRect(frame, trailingSide(d.cornerX), trailingSide(d.cornerY), r)
		}
		return cornerThirdRect(frame, d.cornerX, d.cornerY)
	case kindCenteredFraction:
		return centeredBand(frame, orientationAxis(frame), d.span)
	case kindOrientedBand:
		return orientedBand(frame, orientationAxis(frame), d)
	case kindVerticalBand:
		return orientedBand(frame, 1, d)
	case kindAxisBand:
		return axisBand(frame, orientationAxis(frame), d.count, d.index)
	case kindGrid:
		return gridCell(frame, d)
	case kindMaxHeight:
		w := min(max(0, window.Width), frame.Width)
		return Rect{window.X, frame.Y, w, frame.Height}
	case kindAlmostMax:
		return almostMaximizeRect(frame, 0, 0)
	case kindCenter:
		return centerExisting(window, frame)
	case kindCenterProminent:
		r := centerExisting(window, frame)
		r.Y -= (frame.Height - r.Height) / 4
		return r
	case kindMove:
		return moveWindow(window, frame, d.direction)
	case kindResize:
		return resizePlacement(window, frame, d.Name)
	case kindHalfDouble:
		return halfDoublePlacement(window, frame, d.Name)
	case kindSpecified:
		defaults := DefaultSettings()
		return specifiedRect(frame, defaults.SpecifiedWidth, defaults.SpecifiedHeight)
	}
	return window
}

// centerExceedsBothAxes reports whether center or center-prominently, applied to
// window within visible, falls into upstream CenterCalculation's branch for a
// window strictly larger than the usable frame in both width and height. That
// branch returns the visible frame with a resulting action of maximize.
func centerExceedsBothAxes(d ActionDefinition, window, visible Rect) bool {
	if d.kind != kindCenter && d.kind != kindCenterProminent {
		return false
	}
	return window.Height > visible.Height && window.Width > visible.Width
}
