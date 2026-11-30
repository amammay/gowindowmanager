package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
)

// gapSharedEdgeTolerance is how far, in points, an edge of a target may sit
// from the matching edge of its usable frame and still count as on the screen
// edge. Grid layouts can leave a remainder of a few points at the far edge; an
// edge further away than this is interior to the screen, and so shared with a
// neighbouring window.
const gapSharedEdgeTolerance = 8.0

// minimumGappedSize is the smallest width or height a gapped target may keep.
// Below it applyWindowGaps returns the ungapped target. This guard deliberately
// differs from upstream, which has no such floor.
const minimumGappedSize = 1.0

// gapEdges records which edges of a target are shared with a neighbouring
// window and therefore receive half of the gap rather than the full gap.
type gapEdges = coop.GapEdges

// gapAxes records which dimensions gaps apply to.
type gapAxes struct {
	horizontal, vertical bool
}

// sharedGapEdges derives the shared edges of an ungapped target from the usable
// frame it was placed on: an edge is shared when it is more than
// gapSharedEdgeTolerance points from the corresponding edge of bounds.
func sharedGapEdges(target, bounds Rect) gapEdges {
	return gapEdges{
		Top:    math.Abs(target.Y-bounds.Y) > gapSharedEdgeTolerance,
		Bottom: math.Abs(bounds.maxY()-target.maxY()) > gapSharedEdgeTolerance,
		Left:   math.Abs(target.X-bounds.X) > gapSharedEdgeTolerance,
		Right:  math.Abs(bounds.maxX()-target.maxX()) > gapSharedEdgeTolerance,
	}
}

// applyWindowGaps insets target by gap on the axes selected, mirroring
// upstream Rectangle's GapCalculation.applyGaps in this repo's Y-down
// coordinates. A shared edge receives half the gap so that two adjacent
// windows are separated by one full gap. With skipTop, a top edge that is not
// shared is returned flush to the screen. A gap of zero or less returns target.
// If the result would be narrower or shorter than minimumGappedSize, target is
// returned unchanged.
func applyWindowGaps(target Rect, axes gapAxes, shared gapEdges, gap float64, skipTop bool) Rect {
	if gap <= 0 {
		return target
	}
	half := gap / 2
	r := target
	if axes.horizontal {
		r.X += gap
		r.Width -= 2 * gap
		if shared.Left {
			r.X -= half
			r.Width += half
		}
		if shared.Right {
			r.Width += half
		}
	}
	if axes.vertical {
		r.Y += gap
		r.Height -= 2 * gap
		if shared.Top {
			r.Y -= half
			r.Height += half
		}
		if shared.Bottom {
			r.Height += half
		}
		if skipTop && !shared.Top {
			r.Y -= gap
			r.Height += gap
		}
	}
	if r.Width < minimumGappedSize || r.Height < minimumGappedSize {
		return target
	}
	return r
}

// gapAxesFor reports which dimensions gaps apply to for a catalogue action.
// Layout actions (halves, corners, thirds, fourths, sixths, eighths, ninths,
// twelfths, sixteenths, corner thirds, vertical bands and thirds, center-half
// and the halve-/double- actions) get both dimensions. maximize follows
// applyToMaximize and maximize-height follows applyToMaximizeHeight. move-left
// and move-right get horizontal gaps, and move-up and move-down vertical gaps,
// only when resizeOnDirectionalMove is set. Every other kind (almost-maximize,
// display transfers, larger/smaller resize, center, center-prominently,
// specified and multi-window actions) gets none. Unknown kinds get none too.
func gapAxesFor(d ActionDefinition, resizeOnDirectionalMove, applyToMaximize, applyToMaximizeHeight bool) gapAxes {
	switch d.kind {
	case kindMax:
		return gapAxes{horizontal: applyToMaximize, vertical: applyToMaximize}
	case kindMaxHeight:
		return gapAxes{vertical: applyToMaximizeHeight}
	case kindMove:
		if !resizeOnDirectionalMove {
			return gapAxes{}
		}
		switch d.direction {
		case "left", "right":
			return gapAxes{horizontal: true}
		case "up", "down":
			return gapAxes{vertical: true}
		}
		return gapAxes{}
	case kindHalf, kindCorner, kindCenteredFraction, kindOrientedBand, kindVerticalBand,
		kindAxisBand, kindGrid, kindHalfDouble:
		return gapAxes{horizontal: true, vertical: true}
	}
	return gapAxes{}
}

// gapTarget applies the session's gaps to target, the final placement of the
// action whose result it is (resultingAction in perform). ds must be the
// display list the target was computed from, already inset by screen edge gaps.
// The shared edges are derived from target before gaps are applied, against
// the usable frame of the display target lies on. halve-* and double-* actions
// share no edges, so they receive the full gap on each applicable side.
func (s *actionSession) gapTarget(target Rect, ds []Display, primary int, action string) Rect {
	if s.gapSize <= 0 || len(ds) == 0 {
		return target
	}
	d, ok := LookupAction(action)
	if !ok {
		return target
	}
	axes := gapAxesFor(d, s.resizeOnDirectionalMove, !s.disableGapsOnMaximize, !s.disableGapsOnMaximizeHeight)
	if !axes.horizontal && !axes.vertical {
		return target
	}
	bounds := ds[BestDisplay(target, ds, primary)].Visible
	var shared gapEdges
	if d.kind != kindHalfDouble {
		shared = sharedGapEdges(target, bounds)
	}
	return applyWindowGaps(target, axes, shared, s.gapSize, s.skipGapTopEdge)
}

// displayTolerance is the edge tolerance for display transfers and deemed
// maximized checks. A gap widens it so a gap-inset window still counts as
// touching the screen edges, as upstream does. Without a gap it is
// displayMoveTolerance.
func (s *actionSession) displayTolerance() float64 {
	return displayMoveTolerance + max(s.gapSize, 0)
}
