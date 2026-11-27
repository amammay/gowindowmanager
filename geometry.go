package main

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

type Rect struct{ X, Y, Width, Height float64 }

// Display is one screen. TopInset is the top safe-area inset in points, which
// is non-zero only for a display with a notch (and always zero where macOS
// does not report safe-area insets).
type Display struct {
	Frame, Visible Rect
	TopInset       float64
}

func (r Rect) maxX() float64 { return r.X + r.Width }
func (r Rect) maxY() float64 { return r.Y + r.Height }
func (r Rect) area() float64 { return max(0, r.Width) * max(0, r.Height) }

type actionKind uint8

const (
	kindMax actionKind = iota
	kindHalf
	kindCorner
	kindCenteredFraction
	kindOrientedBand
	kindVerticalBand
	kindAxisBand
	kindGrid
	kindMaxHeight
	kindAlmostMax
	kindCenter
	kindCenterProminent
	kindMove
	kindDisplayNext
	kindDisplayPrev
	kindDisplayIndex
	kindResize
	kindHalfDouble
	kindSpecified
	kindMultiWindow
	// kindStackCycle is a stacked-window cycle (cycle-stacked-windows). It raises
	// windows of another stack and is never a placement.
	kindStackCycle
	// kindTodo is a Todo reflow (left-todo, right-todo). It moves the Todo window
	// and the windows on its display, and is never a placement.
	kindTodo
)

type ActionDefinition struct {
	Name, Description                                        string
	Aliases                                                  []string
	kind                                                     actionKind
	axis, index, count                                       int
	span                                                     float64
	cornerX, cornerY                                         int
	colsLandscape, rowsLandscape, colsPortrait, rowsPortrait int
	gridIndex                                                int
	transposePortrait                                        bool
	direction                                                string
}

var actionDefinitions = makeActionDefinitions()
var actionByName = makeActionIndex()

func makeActionDefinitions() []ActionDefinition {
	var defs []ActionDefinition
	add := func(d ActionDefinition) { d.Description = strings.ReplaceAll(d.Name, "-", " "); defs = append(defs, d) }
	for _, d := range []ActionDefinition{
		{Name: "tile-active-app", kind: kindMultiWindow},
		{Name: "cascade-active-app", kind: kindMultiWindow},
		{Name: "tile-all", kind: kindMultiWindow},
		{Name: "cascade-all", kind: kindMultiWindow},
		{Name: "reverse-all", kind: kindMultiWindow},
		{Name: "tile-rows", kind: kindMultiWindow},
		{Name: "tile-columns", kind: kindMultiWindow},
		{Name: "cycle-stacked-windows", kind: kindStackCycle, direction: "forward"},
		{Name: "cycle-stacked-windows-backward", kind: kindStackCycle, direction: "backward"},
		{Name: "left-todo", kind: kindTodo},
		{Name: "right-todo", kind: kindTodo},
		{Name: "maximize", Aliases: []string{"max"}, kind: kindMax},
		{Name: "left-half", Aliases: []string{"left"}, kind: kindHalf, direction: "left"},
		{Name: "right-half", Aliases: []string{"right"}, kind: kindHalf, direction: "right"},
		{Name: "top-half", kind: kindHalf, direction: "top"},
		{Name: "bottom-half", kind: kindHalf, direction: "bottom"},
		{Name: "top-left", kind: kindCorner, cornerX: -1, cornerY: -1},
		{Name: "top-right", kind: kindCorner, cornerX: 1, cornerY: -1},
		{Name: "bottom-left", kind: kindCorner, cornerX: -1, cornerY: 1},
		{Name: "bottom-right", kind: kindCorner, cornerX: 1, cornerY: 1},
		{Name: "center-half", kind: kindCenteredFraction, span: .5},
		{Name: "first-third", kind: kindOrientedBand, index: 0, count: 3, span: 1.0 / 3},
		{Name: "center-third", kind: kindOrientedBand, index: 1, count: 3, span: 1.0 / 3},
		{Name: "last-third", kind: kindOrientedBand, index: 2, count: 3, span: 1.0 / 3},
		{Name: "first-two-thirds", kind: kindOrientedBand, index: 0, count: 3, span: 2.0 / 3},
		{Name: "center-two-thirds", kind: kindOrientedBand, index: 1, count: 3, span: 2.0 / 3},
		{Name: "last-two-thirds", kind: kindOrientedBand, index: 2, count: 3, span: 2.0 / 3},
		{Name: "first-fourth", kind: kindOrientedBand, index: 0, count: 4, span: .25},
		{Name: "second-fourth", kind: kindOrientedBand, index: 1, count: 4, span: .25},
		{Name: "third-fourth", kind: kindOrientedBand, index: 2, count: 4, span: .25},
		{Name: "last-fourth", kind: kindOrientedBand, index: 3, count: 4, span: .25},
		{Name: "first-three-fourths", kind: kindOrientedBand, index: 0, count: 4, span: .75},
		{Name: "center-three-fourths", kind: kindOrientedBand, index: 1, count: 4, span: .75},
		{Name: "last-three-fourths", kind: kindOrientedBand, index: 3, count: 4, span: .75},
		{Name: "top-vertical-third", kind: kindVerticalBand, index: 0, count: 3, span: 1.0 / 3},
		{Name: "middle-vertical-third", kind: kindVerticalBand, index: 1, count: 3, span: 1.0 / 3},
		{Name: "bottom-vertical-third", kind: kindVerticalBand, index: 2, count: 3, span: 1.0 / 3},
		{Name: "top-vertical-two-thirds", kind: kindVerticalBand, index: 0, count: 3, span: 2.0 / 3},
		{Name: "bottom-vertical-two-thirds", kind: kindVerticalBand, index: 2, count: 3, span: 2.0 / 3},
		{Name: "top-left-third", kind: kindCorner, cornerX: -1, cornerY: -1, span: 1.0 / 3},
		{Name: "top-right-third", kind: kindCorner, cornerX: 1, cornerY: -1, span: 1.0 / 3},
		{Name: "bottom-left-third", kind: kindCorner, cornerX: -1, cornerY: 1, span: 1.0 / 3},
		{Name: "bottom-right-third", kind: kindCorner, cornerX: 1, cornerY: 1, span: 1.0 / 3},
		{Name: "maximize-height", kind: kindMaxHeight},
		{Name: "almost-maximize", kind: kindAlmostMax},
		{Name: "center", kind: kindCenter},
		{Name: "center-prominently", kind: kindCenterProminent},
		{Name: "specified", kind: kindSpecified},
		{Name: "move-left", kind: kindMove, direction: "left"},
		{Name: "move-right", kind: kindMove, direction: "right"},
		{Name: "move-up", kind: kindMove, direction: "up"},
		{Name: "move-down", kind: kindMove, direction: "down"},
		{Name: "next-display", kind: kindDisplayNext},
		{Name: "previous-display", kind: kindDisplayPrev},
	} {
		add(d)
	}
	for _, name := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height", "halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right", "double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		kind := kindResize
		if strings.HasPrefix(name, "halve-") || strings.HasPrefix(name, "double-") {
			kind = kindHalfDouble
		}
		add(ActionDefinition{Name: name, kind: kind})
	}

	// Rectangle's grid catalogue is row-major on most displays. Sixth actions
	// transpose their row and column on portrait screens; eighths and twelfths
	// retain the row-major ordinal in their portrait grids.
	grid := func(names []string, cl, rl, cp, rp int, transpose bool) {
		for i, name := range names {
			add(ActionDefinition{Name: name, kind: kindGrid, colsLandscape: cl, rowsLandscape: rl, colsPortrait: cp, rowsPortrait: rp, gridIndex: i, transposePortrait: transpose})
		}
	}
	grid([]string{"top-left-sixth", "top-center-sixth", "top-right-sixth", "bottom-left-sixth", "bottom-center-sixth", "bottom-right-sixth"}, 3, 2, 2, 3, true)
	grid([]string{"top-left-eighth", "top-center-left-eighth", "top-center-right-eighth", "top-right-eighth", "bottom-left-eighth", "bottom-center-left-eighth", "bottom-center-right-eighth", "bottom-right-eighth"}, 4, 2, 2, 4, false)
	grid([]string{"top-left-ninth", "top-center-ninth", "top-right-ninth", "middle-left-ninth", "middle-center-ninth", "middle-right-ninth", "bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth"}, 3, 3, 3, 3, false)
	grid([]string{"top-left-twelfth", "top-center-left-twelfth", "top-center-right-twelfth", "top-right-twelfth", "middle-left-twelfth", "middle-center-left-twelfth", "middle-center-right-twelfth", "middle-right-twelfth", "bottom-left-twelfth", "bottom-center-left-twelfth", "bottom-center-right-twelfth", "bottom-right-twelfth"}, 4, 3, 3, 4, false)
	grid([]string{"top-left-sixteenth", "top-center-left-sixteenth", "top-center-right-sixteenth", "top-right-sixteenth", "upper-middle-left-sixteenth", "upper-middle-center-left-sixteenth", "upper-middle-center-right-sixteenth", "upper-middle-right-sixteenth", "lower-middle-left-sixteenth", "lower-middle-center-left-sixteenth", "lower-middle-center-right-sixteenth", "lower-middle-right-sixteenth", "bottom-left-sixteenth", "bottom-center-left-sixteenth", "bottom-center-right-sixteenth", "bottom-right-sixteenth"}, 4, 4, 4, 4, false)
	for _, n := range []int{6, 8} {
		for i := 0; i < n; i++ {
			name := ordinalName(i+1, n) + "-vertical-" + ordinalWord(n)
			add(ActionDefinition{Name: name, kind: kindAxisBand, index: i, count: n, span: 1.0 / float64(n)})
		}
	}
	for i := 0; i < 9; i++ {
		word := []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}[i]
		add(ActionDefinition{Name: "display-" + word, Aliases: []string{fmt.Sprintf("display-%d", i+1)}, kind: kindDisplayIndex, index: i})
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	return defs
}

func ordinalName(index, count int) string {
	words := []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "last"}
	if index == count {
		return "last"
	}
	return words[index-1]
}
func ordinalWord(n int) string {
	if n == 6 {
		return "sixth"
	}
	return "eighth"
}

func makeActionIndex() map[string]ActionDefinition {
	m := make(map[string]ActionDefinition, len(actionDefinitions)*2)
	for _, d := range actionDefinitions {
		m[d.Name] = d
		for _, a := range d.Aliases {
			m[a] = d
		}
	}
	return m
}

func LookupAction(name string) (ActionDefinition, bool) { d, ok := actionByName[name]; return d, ok }
func IsAction(name string) bool                         { _, ok := LookupAction(name); return ok }
func ActionList() []ActionDefinition                    { return append([]ActionDefinition(nil), actionDefinitions...) }
func FormatActionList() string {
	var b strings.Builder
	for _, d := range actionDefinitions {
		fmt.Fprintf(&b, "%-38s %s\n", d.Name, d.Description)
	}
	fmt.Fprintf(&b, "%-38s %s\n", "restore", "restore the focused window in the current listener session")
	return b.String()
}

func overlapArea(a, b Rect) float64 {
	w := min(a.maxX(), b.maxX()) - max(a.X, b.X)
	h := min(a.maxY(), b.maxY()) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// BestDisplay is BestDisplayOrdered with the default screen ordering.
func BestDisplay(window Rect, displays []Display, primary int) int {
	return BestDisplayOrdered(window, displays, primary, screenOrderingYThenMinX)
}

// BestDisplayOrdered is the index in displays of the display a window is on, as
// upstream ScreenDetection.screenContaining decides it over the ordered
// screens: the first ordered display whose frame wholly contains the window,
// else the first ordered display with the strictly largest overlap. A window
// that overlaps no display falls back to primary (upstream uses NSScreen.main).
func BestDisplayOrdered(window Rect, displays []Display, primary, ordering int) int {
	if len(displays) == 0 {
		return -1
	}
	if primary < 0 || primary >= len(displays) {
		primary = 0
	}
	order := make([]int, len(displays))
	for i := range order {
		order[i] = i
	}
	orderedDisplays := OrderedDisplaysByX(displays, ordering)
	pos := func(i int) int {
		for j, d := range orderedDisplays {
			if d == displays[i] {
				return j
			}
		}
		return i
	}
	sort.SliceStable(order, func(a, b int) bool { return pos(order[a]) < pos(order[b]) })
	best, area := primary, 0.0
	for _, i := range order {
		f := displays[i].Frame
		if window.X >= f.X && window.Y >= f.Y && window.maxX() <= f.maxX() && window.maxY() <= f.maxY() {
			return i
		}
		if a := overlapArea(window, f); a > area {
			best, area = i, a
		}
	}
	return best
}

const (
	screenOrderingMidX = iota + 1
	screenOrderingMinX
	screenOrderingYThenMinX
)

func OrderedDisplays(displays []Display) []Display {
	return OrderedDisplaysByX(displays, screenOrderingYThenMinX)
}

// OrderedDisplaysByX follows Rectangle's ScreenOrdering values: 1 sorts by
// center X, 2 by minimum X, and 3 sorts bands of vertically overlapping displays
// top-to-bottom, each by minimum X. Stable sorting keeps the native input order
// for equal keys.
func OrderedDisplaysByX(displays []Display, ordering int) []Display {
	out := append([]Display(nil), displays...)
	switch ordering {
	case screenOrderingMidX:
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i].Frame, out[j].Frame
			return a.X+a.Width/2 < b.X+b.Width/2
		})
	case screenOrderingMinX:
		sort.SliceStable(out, func(i, j int) bool { return out[i].Frame.X < out[j].Frame.X })
	default:
		out = orderedDisplaysInBands(out)
	}
	return out
}

// orderedDisplaysInBands ports upstream 2.0.5 ScreenDetection.order for yThenMinX
// (edb511e): displays are grouped into horizontal bands of vertically overlapping
// displays, top band first, and each band is sorted left to right. The result
// depends only on the layout, not on the order the displays are listed in, unlike
// the old pairwise comparator, which was intransitive for staircase layouts. In
// this top-left space a display's top edge is Y and its bottom edge is maxY.
func orderedDisplaysInBands(ds []Display) []Display {
	byTop := append([]Display(nil), ds...)
	sort.SliceStable(byTop, func(i, j int) bool {
		a, b := byTop[i].Frame, byTop[j].Frame
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return a.maxY() < b.maxY()
	})
	var bands [][]Display
	bandBottom := 0.0
	for _, d := range byTop {
		if len(bands) > 0 && d.Frame.Y < bandBottom {
			bands[len(bands)-1] = append(bands[len(bands)-1], d)
			bandBottom = max(bandBottom, d.Frame.maxY())
			continue
		}
		bands = append(bands, []Display{d})
		bandBottom = d.Frame.maxY()
	}
	out := make([]Display, 0, len(ds))
	for _, band := range bands {
		sort.SliceStable(band, func(i, j int) bool {
			a, b := band[i].Frame, band[j].Frame
			if a.X != b.X {
				return a.X < b.X
			}
			return a.maxY() < b.maxY()
		})
		out = append(out, band...)
	}
	return out
}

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

func orderedDisplayIndex(displays, ordered []Display, index int) int {
	if index < 0 || index >= len(displays) {
		return 0
	}
	for i, display := range ordered {
		if display == displays[index] {
			return i
		}
	}
	return 0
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
		if frame.Width > frame.Height {
			return centeredBand(frame, 0, d.span)
		}
		return centeredBand(frame, 1, d.span)
	case kindOrientedBand:
		axis := 1
		if frame.Width > frame.Height {
			axis = 0
		}
		return orientedBand(frame, axis, d)
	case kindVerticalBand:
		return orientedBand(frame, 1, d)
	case kindAxisBand:
		if frame.Width > frame.Height {
			return axisBand(frame, 0, d.count, d.index)
		}
		return axisBand(frame, 1, d.count, d.index)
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

const resizeStep = 30.0
const resizeWidthStep = 30.0
const edgeCurtain = 5.0
const defaultMinimumWindowFraction = 0.25

// minimumWindowFraction is Rectangle's minimumWindowFraction: a non-finite
// value or one outside [0, 1] selects 0.25.
func minimumWindowFraction(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
		return defaultMinimumWindowFraction
	}
	return v
}

// atEdge reports whether a distance to an edge is within the tolerance tol.
func atEdge(gap, tol float64) bool { return math.Abs(gap) <= tol }

// resizePlacementWithSteps is Rectangle's ChangeSizeCalculation with
// configurable steps and the default 25% shrink minimum. sizeStep is used by
// larger, smaller, larger-height and smaller-height; widthStep is used by
// larger-width and smaller-width.
func resizePlacementWithSteps(w, bounds Rect, action string, sizeStep, widthStep float64) Rect {
	return resizePlacementWithMinimums(w, bounds, action, sizeStep, widthStep, defaultMinimumWindowFraction, defaultMinimumWindowFraction)
}

// resizePlacementWithMinimums is resizePlacementWithSteps with the shrink
// minimum given as width and height fractions of the visible bounds.
func resizePlacementWithMinimums(w, bounds Rect, action string, sizeStep, widthStep, minWidthFraction, minHeightFraction float64) Rect {
	return resizePlacementWithCurtain(w, bounds, action, sizeStep, widthStep, minWidthFraction, minHeightFraction, 0, true, false)
}

// resizePlacementWithCurtain is resizePlacementWithMinimums with Rectangle's
// curtainChangeSize and smallerShrinksMaximizedHeight preferences. When curtain
// is false no edge pinning is applied. Upstream computes in bottom-origin
// coordinates, where the origin moves by floor(offset/2); in this package's
// top-origin coordinates the top edge moves by ceil(offset/2) (the two agree for
// even offsets). When smallerShrinksMaximizedHeight is
// true, smaller skips the top/bottom edge curtain like smaller-height does.
//
// gap is the window gap, as upstream's ChangeSizeCalculation uses it: when it is
// positive, a window within gap points of an edge counts as against that edge,
// is pinned gap points inside it, and a window against all four edges is
// maximized. When gap is zero or negative (gaps off), the 5-point edge tolerance
// applies and pinning is flush to the edges. Upstream would apply a negative gap
// as a raw offset; here it is treated as 0.
func resizePlacementWithCurtain(w, bounds Rect, action string, sizeStep, widthStep, minWidthFraction, minHeightFraction, gap float64, curtain, smallerShrinksMaximizedHeight bool) Rect {
	g := max(0, gap)
	tol := edgeCurtain
	if g > 0 {
		tol = g
	}
	r := w
	widthOffset, heightOffset := 0.0, 0.0
	switch action {
	case "larger":
		widthOffset, heightOffset = sizeStep, sizeStep
	case "smaller":
		widthOffset, heightOffset = -sizeStep, -sizeStep
	case "larger-width":
		widthOffset = widthStep
	case "smaller-width":
		widthOffset = -widthStep
	case "larger-height":
		heightOffset = sizeStep
	case "smaller-height":
		heightOffset = -sizeStep
	}
	maximized := atEdge(w.X-bounds.X, tol) && atEdge(w.maxX()-bounds.maxX(), tol) && atEdge(w.Y-bounds.Y, tol) && atEdge(w.maxY()-bounds.maxY(), tol)
	if widthOffset < 0 && maximized && (action == "smaller" || action == "smaller-width") {
		r.Width = w.Width + widthOffset
		r.X = w.X - math.Floor(widthOffset/2)
	} else if widthOffset != 0 {
		r.Width = w.Width + widthOffset
		r.X = w.X - math.Floor(widthOffset/2)
		if curtain {
			left, right := atEdge(w.X-bounds.X, tol), atEdge(w.maxX()-bounds.maxX(), tol)
			if right {
				r.X = bounds.maxX() - r.Width - g
				if left {
					r.Width = max(1, bounds.Width-2*g)
				}
			}
			if left {
				r.X = bounds.X + g
			}
		}
		if r.Width >= bounds.Width {
			r.Width = bounds.Width
		}
	}
	if heightOffset < 0 && maximized && (action == "smaller" || action == "smaller-height") {
		r.Height = w.Height + heightOffset
		r.Y = w.Y - math.Ceil(heightOffset/2)
	} else if heightOffset != 0 {
		r.Height = w.Height + heightOffset
		r.Y = w.Y - math.Ceil(heightOffset/2)
		top, bottom := atEdge(w.Y-bounds.Y, tol), atEdge(w.maxY()-bounds.maxY(), tol)
		heightCurtain := curtain && action != "smaller-height" && !(smallerShrinksMaximizedHeight && action == "smaller")
		if heightCurtain && top {
			r.Y = bounds.Y + g
			if bottom {
				r.Height = max(1, bounds.Height-2*g)
			}
		}
		if heightCurtain && bottom {
			r.Y = bounds.maxY() - r.Height - g
		}
		if r.Height >= bounds.Height {
			r.Height = bounds.Height
			r.Y = w.Y
		}
	}
	if (action == "smaller" || action == "smaller-width" || action == "smaller-height") && resizeTooSmall(r, bounds, minWidthFraction, minHeightFraction) {
		return w
	}
	return constrainResize(r, bounds)
}

func resizePlacement(w, bounds Rect, action string) Rect {
	return resizePlacementWithSteps(w, bounds, action, resizeStep, resizeWidthStep)
}

// resizeTooSmall reports whether r is below the minimum width or height, each
// a fraction of bounds with a 1-point floor.
func resizeTooSmall(r, bounds Rect, minWidthFraction, minHeightFraction float64) bool {
	minW := max(1, math.Floor(bounds.Width*minWidthFraction))
	minH := max(1, math.Floor(bounds.Height*minHeightFraction))
	return r.Width < minW || r.Height < minH
}

// halfDoublePlacement is halfDoublePlacementWithMinimums with the default 25%
// shrink minimum.
func halfDoublePlacement(w, bounds Rect, action string) Rect {
	return halfDoublePlacementWithMinimums(w, bounds, action, defaultMinimumWindowFraction, defaultMinimumWindowFraction)
}

// halfDoublePlacementWithMinimums computes the halve-* and double-* actions. A
// halve that would fall below the given width or height fraction of bounds
// leaves w unchanged. double-* actions are never rejected.
func halfDoublePlacementWithMinimums(w, bounds Rect, action string, minWidthFraction, minHeightFraction float64) Rect {
	r := w
	switch action {
	case "halve-height-up":
		r.Height = w.Height * .5
		r.Y = w.Y
	case "halve-height-down":
		r.Height = w.Height * .5
		r.Y = w.Y + w.Height - r.Height
	case "halve-width-left":
		r.Width = w.Width * .5
		r.X = w.X
	case "halve-width-right":
		r.Width = w.Width * .5
		r.X = w.X + w.Width - r.Width
	case "double-height-up":
		r.Height = w.Height * 2
		r.Y = w.Y - w.Height
	case "double-height-down":
		r.Height = w.Height * 2
		r.Y = w.Y
	case "double-width-left":
		r.Width = w.Width * 2
		r.X = w.X - w.Width
	case "double-width-right":
		r.Width = w.Width * 2
		r.X = w.X
	}
	if strings.HasPrefix(action, "halve-") && resizeTooSmall(r, bounds, minWidthFraction, minHeightFraction) {
		return w
	}
	return constrainResize(r, bounds)
}

// Resize commands stay inside the selected visible frame in this prototype. When a
// doubled window cannot fit, its size is capped before its origin is clamped.
func constrainResize(r, bounds Rect) Rect {
	if r.Width > bounds.Width {
		r.Width = bounds.Width
	}
	if r.Height > bounds.Height {
		r.Height = bounds.Height
	}
	r.X = clamp(r.X, bounds.X, bounds.maxX()-r.Width)
	r.Y = clamp(r.Y, bounds.Y, bounds.maxY()-r.Height)
	return r
}

// centerOffsetY is the distance from the top of a span of the given height to
// the top of a window of height size centered in it. Upstream centers in
// bottom-origin coordinates, y = round((span-size)/2) above the bottom, and
// flips the result; in this package's top-origin coordinates that is
// (span-size) - round((span-size)/2), which differs from round((span-size)/2)
// by one point whenever span-size is an odd number of points (or any
// half-point). Horizontal centering needs no flip.
func centerOffsetY(span, size float64) float64 {
	d := span - size
	return d - math.Round(d/2)
}

func centeredRect(f Rect, w, h float64) Rect {
	w = min(w, f.Width)
	h = min(h, f.Height)
	return Rect{f.X + math.Round((f.Width-w)/2), f.Y + math.Round((f.Height-h)/2), w, h}
}

// almostMaximizeRect is a port of Rectangle's AlmostMaximizeCalculation. Each
// fraction applies to the visible frame; a value that is not in (0, 1] selects
// upstream's 0.9 fallback. The result is centered on frame.
func almostMaximizeRect(frame Rect, widthFraction, heightFraction float64) Rect {
	if !(widthFraction > 0 && widthFraction <= 1) {
		widthFraction = .9
	}
	if !(heightFraction > 0 && heightFraction <= 1) {
		heightFraction = .9
	}
	w := math.Round(frame.Width * widthFraction)
	h := math.Round(frame.Height * heightFraction)
	return Rect{math.Round((frame.Width-w)/2) + frame.X, frame.Y + centerOffsetY(frame.Height, h), w, h}
}

// specifiedRect is a port of Rectangle's SpecifiedCalculation. A value <= 1 is a
// fraction of the visible frame; a larger width is rounded and capped to the
// visible width. A larger height is rounded but NOT capped to the visible
// height, matching upstream: an oversized height extends above and below the
// display as the centering formula gives. The result is centered on f.
func specifiedRect(frame Rect, width, height float64) Rect {
	h := frame.Height * height
	if height > 1 {
		h = math.Round(height)
	}
	w := frame.Width * width
	if width > 1 {
		w = min(frame.Width, math.Round(width))
	}
	x := math.Round((frame.Width-w)/2) + frame.X
	y := frame.Y + centerOffsetY(frame.Height, h)
	return Rect{x, y, w, h}
}

func centeredBand(f Rect, axis int, fraction float64) Rect {
	if axis == 0 {
		w := math.Round(f.Width * fraction)
		return Rect{f.X + math.Round((f.Width-w)/2), f.Y, w, f.Height}
	}
	h := math.Round(f.Height * fraction)
	// Upstream centers in bottom-origin coordinates, so the top offset mirrors the rounding.
	return Rect{f.X, f.Y + centerOffsetY(f.Height, h), f.Width, h}
}

// centerHalfCycleRect is Rectangle's CenterHalfCalculation for one cycle
// size: a centered band covering fraction of the visible frame, along the
// width on a landscape frame and along the height otherwise.
func centerHalfCycleRect(f Rect, fraction float64) Rect {
	if f.Width > f.Height {
		return centeredBand(f, 0, fraction)
	}
	return centeredBand(f, 1, fraction)
}

func axisBand(f Rect, axis, count, index int) Rect {
	length := f.Width
	if axis == 1 {
		length = f.Height
	}
	start := math.Floor(length * float64(index) / float64(count))
	end := math.Floor(length * float64(index+1) / float64(count))
	if axis == 0 {
		return Rect{f.X + start, f.Y, end - start, f.Height}
	}
	return Rect{f.X, f.Y + start, f.Width, end - start}
}

// bandSpan places the band of a third, two-thirds, fourth or three-fourths
// action along a side of the given length, measured from the leading (left or
// top) edge as the landscape statements of the pinned calculations measure it.
// The centered bands are measured from the bottom edge in Cocoa coordinates, so
// a vertical band mirrors its start (mirrored); the division remainders fall
// where upstream's floor and unfloored terms put them.
func bandSpan(length float64, d ActionDefinition) (start, size float64, mirrored bool) {
	switch d.count {
	case 3:
		switch {
		case d.span < .5 && d.index == 1:
			// The center third fills what the first and last thirds leave.
			third := math.Floor(length / 3)
			return third, length - third*2, true
		case d.span < .5:
			size = math.Floor(length / 3)
		case d.index == 1:
			size = math.Floor(length/3) * 2
			return math.Floor((length - size) / 2), size, true
		default:
			size = math.Floor(length * 2 / 3)
		}
	case 4:
		switch {
		case d.span < .5:
			size = math.Floor(length / 4)
			if d.index > 0 && d.index < 3 {
				return size * float64(d.index), size, false
			}
		case d.index == 1:
			return math.Floor(length/4) / 2, length / 4 * 3, true
		default:
			size = math.Floor(length * 3 / 4)
		}
	}
	if d.index == d.count-1 {
		return length - size, size, false
	}
	return 0, size, false
}

func orientedBand(f Rect, axis int, d ActionDefinition) Rect {
	length := f.Width
	if axis == 1 {
		length = f.Height
	}
	start, size, mirrored := bandSpan(length, d)
	if axis == 0 {
		return Rect{f.X + start, f.Y, size, f.Height}
	}
	if mirrored {
		start = length - start - size
	}
	return Rect{f.X, f.Y + start, f.Width, size}
}

// cornerThirdRect is Rectangle's top/bottom left/right third: two thirds of the
// width by half the height on a landscape frame, half the width by two thirds
// of the height otherwise. The right cells start at an unfloored third (or
// half) of the width. Only the landscape top-left cell starts at the remainder
// of half the height, as upstream's maxY - height / 2 does. A portrait top cell
// stays in the visible frame; upstream's maxY - height / 3 puts it above the
// display.
func cornerThirdRect(f Rect, xside, yside int) Rect {
	var w, h, right float64
	top := f.Y
	if f.Width > f.Height {
		w, h, right = math.Floor(2.0*f.Width/3.0), math.Floor(f.Height/2.0), f.Width/3.0
		if xside < 0 {
			top = f.Y + f.Height/2.0 - h
		}
	} else {
		w, h, right = math.Floor(f.Width/2.0), math.Floor(2.0*f.Height/3.0), f.Width/2.0
	}
	x, y := f.X, top
	if xside > 0 {
		x = f.X + right
	}
	if yside > 0 {
		y = f.maxY() - h
	}
	return Rect{x, y, w, h}
}

func gridCell(f Rect, d ActionDefinition) Rect {
	cols, rows, orientation := d.colsLandscape, d.rowsLandscape, 0
	if f.Width <= f.Height {
		cols, rows, orientation = d.colsPortrait, d.rowsPortrait, 1
	}
	p := gridPlacements[d.Name][orientation]
	cellW, cellH := math.Floor(f.Width/float64(cols)), math.Floor(f.Height/float64(rows))
	x := f.X + cellW*float64(p.col)
	if p.xRight {
		x = f.maxX() - cellW
	}
	y := f.Y + cellH*float64(p.row)
	if p.yBottom {
		y = f.maxY() - cellH*float64(rows-p.row)
	}
	return Rect{x, y, cellW, cellH}
}

func centerExisting(w, f Rect) Rect {
	wid, hei := w.Width, w.Height
	if wid > f.Width {
		wid = f.Width
	}
	if hei > f.Height {
		hei = f.Height
	}
	return Rect{f.X + math.Round((f.Width-wid)/2), f.Y + centerOffsetY(f.Height, hei), wid, hei}
}

// moveWindow is Rectangle's directional move with the default centering on
// the other axis.
func moveWindow(w, f Rect, direction string) Rect {
	return moveWindowWithCentering(w, f, direction, true)
}

// moveWindowWithCentering is Rectangle's MoveLeftRightCalculation and
// MoveUpDownCalculation with the centeredDirectionalMove preference. When
// centered is false the window keeps its position on the other axis, unless
// it is at least as large as the bounds on that axis, in which case it is
// pinned to the start of the bounds as upstream does.
func moveWindowWithCentering(w, f Rect, direction string, centered bool) Rect {
	wid, hei := w.Width, w.Height
	if wid > f.Width {
		wid = f.Width
	}
	if hei > f.Height {
		hei = f.Height
	}
	x, y := w.X, w.Y
	switch direction {
	case "left", "right":
		if direction == "left" {
			x = f.X
		} else {
			x = f.maxX() - wid
		}
		if centered {
			y = f.Y + centerOffsetY(f.Height, hei)
		} else if w.Height >= f.Height {
			y = f.Y
		}
	case "up", "down":
		if direction == "up" {
			y = f.Y
		} else {
			y = f.maxY() - hei
		}
		if centered {
			x = f.X + math.Round((f.Width-wid)/2)
		} else if w.Width >= f.Width {
			x = f.X
		}
	}
	return Rect{x, y, wid, hei}
}

// moveWindowResized is Rectangle's directional move with the
// resizeOnDirectionalMove preference: the window is first resized along the
// move axis to floor(fraction * bounds) and then moved like
// moveWindowWithCentering. The other-axis size and the "at least as large as
// the bounds" pinning use the window's original size, as upstream does.
func moveWindowResized(w, f Rect, direction string, fraction float64, centered bool) Rect {
	switch direction {
	case "left", "right":
		w.Width = math.Floor(f.Width * fraction)
	case "up", "down":
		w.Height = math.Floor(f.Height * fraction)
	}
	return moveWindowWithCentering(w, f, direction, centered)
}

func transferPlacement(window Rect, displays []Display, current int, d ActionDefinition) (Rect, error) {
	return transferPlacementWithTolerance(window, displays, current, d, displayMoveTolerance)
}

// transferPlacementWithTolerance is transferPlacement with the edge tolerance
// supplied by the caller.
func transferPlacementWithTolerance(window Rect, displays []Display, current int, d ActionDefinition, tolerance float64) (Rect, error) {
	ordered := displays
	sourceIndex := current
	if sourceIndex < 0 || sourceIndex >= len(ordered) {
		return Rect{}, errNoDisplays
	}
	source := displays[current]
	index := sourceIndex
	switch d.kind {
	case kindDisplayNext:
		index = (sourceIndex + 1) % len(ordered)
	case kindDisplayPrev:
		index = (sourceIndex + len(ordered) - 1) % len(ordered)
	case kindDisplayIndex:
		index = d.index
		if index >= len(ordered) {
			return Rect{}, fmt.Errorf("%s requested, but only %d displays are available", d.Name, len(ordered))
		}
	}
	if d.kind == kindDisplayIndex && index == sourceIndex {
		return window, nil
	}
	if len(ordered) < 2 {
		return Rect{}, errors.New("display transfer requires at least two displays")
	}
	return transferRect(window, source.Visible, ordered[index].Visible, tolerance), nil
}

// transferRect ports Rectangle's edge-preserving per-axis display transfer:
// touching both edges spans the destination; one edge preserves its inset;
// otherwise size and relative center are retained. Oversize windows are clamped.
func transferRect(window, source, destination Rect, tolerance float64) Rect {
	if source.Width <= 0 || source.Height <= 0 || destination.Width <= 0 || destination.Height <= 0 {
		return window
	}
	x := transferAxis(window.X, window.Width, source.X, source.Width, destination.X, destination.Width, tolerance)
	y := transferAxis(window.Y, window.Height, source.Y, source.Height, destination.Y, destination.Height, tolerance)
	if (source.Width > source.Height && destination.Height > destination.Width) || (source.Height > source.Width && destination.Width > destination.Height) {
		if x.both && y.oneEdge {
			if window.Width < x.length {
				x = axisSpan{origin: destination.X + (destination.Width-window.Width)/2, length: window.Width, both: true}
			}
		}
		if y.both && x.oneEdge {
			if window.Height < y.length {
				y = axisSpan{origin: destination.Y + (destination.Height-window.Height)/2, length: window.Height, both: true}
			}
		}
	}
	return Rect{x.origin, y.origin, x.length, y.length}
}

type axisSpan struct {
	origin, length float64
	both, oneEdge  bool
}

func transferAxis(pos, size, src, srcSize, dst, dstSize, tol float64) axisSpan {
	if srcSize <= 0 || dstSize <= 0 {
		return axisSpan{origin: pos, length: size}
	}
	start := pos - src
	end := src + srcSize - (pos + size)
	atStart, atEnd := start <= tol, end <= tol
	if atStart && atEnd {
		s := clamp(start, 0, dstSize/2)
		e := clamp(end, 0, dstSize/2)
		return axisSpan{dst + s, dstSize - s - e, true, false}
	}
	length := min(size, dstSize)
	slack := dstSize - length
	if atStart {
		return axisSpan{dst + clamp(start, 0, slack), length, false, true}
	}
	if atEnd {
		return axisSpan{dst + dstSize - length - clamp(end, 0, slack), length, false, true}
	}
	center := (pos + size/2 - src) / srcSize
	origin := dst + center*dstSize - length/2
	return axisSpan{clamp(origin, dst, dst+slack), length, false, false}
}
func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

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
