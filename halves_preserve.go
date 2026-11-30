package main

import "math"

// halvesPreserveTolerance is the slack, in points, when matching a window's
// position or extent against a docked half, quarter or cycle size.
const halvesPreserveTolerance = 10

// halvesPreserveOptions carries the settings that shape one half action under
// halvesPreserveOtherAxisSize.
type halvesPreserveOptions struct {
	resizes    bool      // repeated commands resize inside a quarter
	split      sideSplit // configured leading/trailing split ratios
	gap        float64   // window gap in points; recognition also accepts gapped halves
	skipTop    bool      // the top gap is skipped, so a top-edge-flush gapped window is recognized
	cycleSizes []float64 // selected cycle fractions in upstream cycling order
}

// Sides along an axis, as halvesAxis.side: the leading edge is the left or the top,
// and the trailing edge is the right or the bottom.
const (
	halvesLeadingSide  = 0
	halvesTrailingSide = 1
)

// halvesAxis describes where a window sits along one axis of the visible frame.
// When docked is true, start and size are the canonical docked extent, not the
// window's own numbers.
type halvesAxis struct {
	docked bool
	side   int // 0 = leading (left or top), 1 = trailing (right or bottom)
	start  float64
	size   float64
}

// halvesPlace returns the docked start for a side and size along one axis.
func halvesPlace(boundsStart, boundsLength float64, side int, size float64) (float64, float64) {
	start := boundsStart
	if side == 1 {
		start = boundsStart + boundsLength - size
	}
	return start, size
}

// halvesExtent returns the docked extent along one axis for a side and fraction.
// It floors the cycled fractions as before; the base split uses halvesBaseExtent.
func halvesExtent(boundsStart, boundsLength float64, side int, fraction float64) (float64, float64) {
	return halvesPlace(boundsStart, boundsLength, side, math.Floor(boundsLength*fraction))
}

// halvesBaseExtent returns the docked extent for a side's base split fraction,
// using the same tolerance as the half placements.
func halvesBaseExtent(boundsStart, boundsLength float64, side int, fraction float64) (float64, float64) {
	return halvesPlace(boundsStart, boundsLength, side, splitExtent(boundsLength, fraction))
}

func halvesMatches(start, size, wantStart, wantSize float64) bool {
	return math.Abs(start-wantStart) <= halvesPreserveTolerance && math.Abs(size-wantSize) <= halvesPreserveTolerance
}

// halvesGappedExtent returns the start and size along one axis of a docked
// candidate after gaps are applied on that axis only, with only the inner shared
// edge of the side set, as upstream's sharedEdge does.
func halvesGappedExtent(visible Rect, horizontal bool, side int, start, size, gap float64, skipTop bool) (float64, float64) {
	target := visible
	var axes gapAxes
	var edges gapEdges
	if horizontal {
		target.X, target.Width = start, size
		axes.horizontal = true
		if side == 0 {
			edges.Right = true
		} else {
			edges.Left = true
		}
	} else {
		target.Y, target.Height = start, size
		axes.vertical = true
		if side == 0 {
			edges.Bottom = true
		} else {
			edges.Top = true
		}
	}
	gapped := applyWindowGaps(target, axes, edges, gap, skipTop)
	if horizontal {
		return gapped.X, gapped.Width
	}
	return gapped.Y, gapped.Height
}

// halvesAxisState classifies a window along one axis of visible. lead is the
// configured leading split fraction on that axis; its complement is also
// recognized, so a window tiled at the configured split is docked. When gap is
// positive, a window whose inset matches the gapped form of a docked candidate
// is docked too, and the canonical ungapped extent is reported.
func halvesAxisState(window, visible Rect, horizontal bool, lead, gap float64, skipTop bool) halvesAxis {
	boundsStart, boundsLength := visible.Y, visible.Height
	windowStart, windowSize := window.Y, window.Height
	if horizontal {
		boundsStart, boundsLength = visible.X, visible.Width
		windowStart, windowSize = window.X, window.Width
	}
	if boundsLength <= 0 {
		return halvesAxis{}
	}
	fractions := []float64{.5, 2.0 / 3, .5, 1.0 / 3, .25, .75, lead, 1 - lead}
	for side := 0; side <= 1; side++ {
		for _, fraction := range fractions {
			candidateStart, candidateSize := halvesExtent(boundsStart, boundsLength, side, fraction)
			if candidateSize >= boundsLength-halvesPreserveTolerance {
				continue
			}
			if halvesMatches(windowStart, windowSize, candidateStart, candidateSize) {
				return halvesAxis{docked: true, side: side, start: candidateStart, size: candidateSize}
			}
			if gap > 0 {
				gappedStart, gappedSize := halvesGappedExtent(visible, horizontal, side, candidateStart, candidateSize, gap, skipTop)
				if halvesMatches(windowStart, windowSize, gappedStart, gappedSize) {
					return halvesAxis{docked: true, side: side, start: candidateStart, size: candidateSize}
				}
			}
		}
	}
	return halvesAxis{}
}

// halvesPreserveOtherAxisRect ports upstream HalvesPreserveOtherAxisSize.rect(for:)
// from Rectangle's WindowCalculation/HalvesPreserveOtherAxisSize.swift to top-left
// origin coordinates. A half action changes only its own axis: a window that spans
// that axis docks to the action's edge, a window docked to the opposite edge expands
// along the axis, and a window docked to the same edge inside a quarter cycles its
// size when the repeat mode resizes. It returns the target rect, the resulting
// action name and true, or false when the action must behave as it does without the
// feature (not a half action, no tiled axis, or a plain half repeated).
//
// This helper uses no gaps and the default cycle sizes; see
// halvesPreserveOtherAxisRectSplit for the configured behavior.
func halvesPreserveOtherAxisRect(window, visible Rect, action string, resizes bool) (Rect, string, bool) {
	return halvesPreserveOtherAxisRectSplit(window, visible, action, halvesPreserveOptions{
		resizes:    resizes,
		split:      defaultSideSplit,
		cycleSizes: cycleSizeFractions(defaultCycleSizeBits),
	})
}

// halvesPreserveOtherAxisRectSplit is halvesPreserveOtherAxisRect with the
// configured split ratios, window gaps and selected cycle sizes. Recognition is
// gap-aware: a tiled window whose inset matches a gapped docked half is docked.
// The docked placement and the first docking along the own axis use the configured
// split ratios. Repeats inside a quarter follow the selected cycle sizes in upstream
// order, wrapping, and start from the first selected size when the current size is
// not selected; with no selected sizes the window is left as it is.
func halvesPreserveOtherAxisRectSplit(window, visible Rect, action string, opts halvesPreserveOptions) (Rect, string, bool) {
	onHorizontal, side, ok := halvesActionAxis(action)
	if !ok || visible.Width <= 0 || visible.Height <= 0 {
		return Rect{}, "", false
	}

	horizontal := halvesAxisState(window, visible, true, opts.split.horizontal, opts.gap, opts.skipTop)
	vertical := halvesAxisState(window, visible, false, opts.split.vertical, opts.gap, opts.skipTop)
	own, other := vertical, horizontal
	ownStart, ownLength := visible.Y, visible.Height
	if onHorizontal {
		own, other = horizontal, vertical
		ownStart, ownLength = visible.X, visible.Width
	}
	newOwn, ok := halvesDockOwnAxis(own, other, ownStart, ownLength, side, opts.split.fraction(onHorizontal, side), opts)
	if !ok {
		return Rect{}, "", false
	}

	if onHorizontal {
		horizontal = newOwn
	} else {
		vertical = newOwn
	}
	return halvesComposeRect(visible, horizontal, vertical), halvesResultAction(horizontal, vertical), true
}

// halvesActionAxis maps a half action to the axis it changes and its side along
// that axis. ok is false for any action that is not a half.
func halvesActionAxis(action string) (onHorizontal bool, side int, ok bool) {
	switch action {
	case "left-half":
		return true, halvesLeadingSide, true
	case "right-half":
		return true, halvesTrailingSide, true
	case "top-half":
		return false, halvesLeadingSide, true
	case "bottom-half":
		return false, halvesTrailingSide, true
	}
	return false, 0, false
}

// halvesDockOwnAxis is the state the half action gives its own axis. A window not
// docked on that axis docks to the action's side at the configured split, when the
// other axis is tiled. A window docked to the same side resizes through the cycle
// sizes when the repeat mode allows. A window docked to the opposite side expands
// to the whole axis. ok is false when the action must behave as it does without
// the feature.
func halvesDockOwnAxis(own, other halvesAxis, ownStart, ownLength float64, side int, base float64, opts halvesPreserveOptions) (halvesAxis, bool) {
	switch {
	case !own.docked:
		if !other.docked {
			return halvesAxis{}, false
		}
		start, size := halvesBaseExtent(ownStart, ownLength, side, base)
		return halvesAxis{docked: true, side: side, start: start, size: size}, true
	case own.side == side:
		if !other.docked {
			return halvesAxis{}, false
		}
		if !opts.resizes || len(opts.cycleSizes) == 0 {
			return own, true
		}
		next := halvesNextCycleSize(own, ownStart, ownLength, side, opts.cycleSizes)
		start, size := halvesExtent(ownStart, ownLength, side, next)
		return halvesAxis{docked: true, side: side, start: start, size: size}, true
	}
	return halvesAxis{}, true
}

// halvesNextCycleSize is the cycle size after the one matching the current docked
// extent, wrapping at the end, as upstream nextCycleSize. When no selected size
// matches, it is the first selected size. cycleSizes must not be empty.
func halvesNextCycleSize(own halvesAxis, ownStart, ownLength float64, side int, cycleSizes []float64) float64 {
	for i, fraction := range cycleSizes {
		start, size := halvesExtent(ownStart, ownLength, side, fraction)
		if halvesMatches(start, size, own.start, own.size) {
			return cycleSizes[(i+1)%len(cycleSizes)]
		}
	}
	return cycleSizes[0]
}

// halvesComposeRect applies the docked axes to visible. An axis that is not docked
// keeps the visible frame's extent.
func halvesComposeRect(visible Rect, horizontal, vertical halvesAxis) Rect {
	rect := visible
	if horizontal.docked {
		rect.X = horizontal.start
		rect.Width = horizontal.size
	}
	if vertical.docked {
		rect.Y = vertical.start
		rect.Height = vertical.size
	}
	return rect
}

// halvesResultAction names the half, quarter or maximize action that produces the rect.
func halvesResultAction(horizontal, vertical halvesAxis) string {
	switch {
	case !horizontal.docked && !vertical.docked:
		return "maximize"
	case horizontal.docked && !vertical.docked:
		if horizontal.side == 0 {
			return "left-half"
		}
		return "right-half"
	case !horizontal.docked && vertical.docked:
		if vertical.side == 0 {
			return "top-half"
		}
		return "bottom-half"
	}
	if vertical.side == 0 {
		if horizontal.side == 0 {
			return "top-left"
		}
		return "top-right"
	}
	if horizontal.side == 0 {
		return "bottom-left"
	}
	return "bottom-right"
}

// halvesPreserveSettings gathers the session's halvesPreserveOtherAxisSize inputs
// for the visible frame of the window being placed.
func (s *actionSession) halvesPreserveSettings(visible Rect) halvesPreserveOptions {
	return halvesPreserveOptions{
		resizes:    subsequentModeResizes(s.subsequentExecutionMode),
		split:      s.splitFor(visible),
		gap:        s.gapSize,
		skipTop:    s.skipGapTopEdge,
		cycleSizes: cycleSizeFractions(s.selectedCycleSizes),
	}
}
