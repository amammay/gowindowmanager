package main

import (
	"math"
	"slices"
	"strings"
)

func subsequentModeEnabled(mode SubsequentExecutionMode) bool {
	return mode != "" && mode != SubsequentNone
}

// thirdFourthHistory is the previous placement a third/fourth sub-position rule
// reads: its action and sub-position, and whether it is still valid (the window
// has not moved since).
type thirdFourthHistory struct {
	Action, SubPosition string
	Valid               bool
}

// thirdFourthPlacement applies the supported third/fourth sub-position rules.
// The returned layout action determines the sub-position recorded on success.
func thirdFourthPlacement(action string, h thirdFourthHistory, window, bounds Rect) (Rect, string) {
	next := nextThirdFourthAction(action, h)
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

// nextThirdFourthAction picks the layout action after action, given the history.
// Unmatched cases return action itself. Each family below cycles through its
// cells in the order the sub-position rules define.
func nextThirdFourthAction(action string, h thirdFourthHistory) string {
	switch action {
	case "first-third":
		return nextFirstThird(h)
	case "last-third":
		return nextLastThird(h)
	case "first-fourth":
		return nextFirstFourth(h)
	case "last-fourth":
		return nextLastFourth(h)
	case "second-fourth":
		return nextSecondFourth(h)
	case "third-fourth":
		return nextThirdFourth(h)
	case "first-two-thirds":
		if h.Valid && h.SubPosition == "two-start" {
			return "last-two-thirds"
		}
	case "last-two-thirds":
		if h.Valid && h.SubPosition == "two-end" {
			return "first-two-thirds"
		}
	case "first-three-fourths":
		if h.Valid && h.SubPosition == "three-start" {
			return "last-three-fourths"
		}
	case "last-three-fourths":
		if h.Valid && h.SubPosition == "three-end" {
			return "first-three-fourths"
		}
	}
	return action
}

// nextFirstThird steps first-third to center-third, then last-third, and steps
// back to center-third from last-third's start.
func nextFirstThird(h thirdFourthHistory) string {
	if h.Valid && h.Action == "first-third" {
		switch h.SubPosition {
		case "third-start":
			return "center-third"
		case "third-middle":
			return "last-third"
		}
	} else if h.Valid && h.Action == "last-third" && h.SubPosition == "third-start" {
		return "center-third"
	}
	return "first-third"
}

// nextLastThird steps last-third to center-third, then first-third, and steps
// back to center-third from first-third's end.
func nextLastThird(h thirdFourthHistory) string {
	if h.Valid && h.Action == "last-third" {
		switch h.SubPosition {
		case "third-end":
			return "center-third"
		case "third-middle":
			return "first-third"
		}
	} else if h.Valid && h.Action == "first-third" && h.SubPosition == "third-end" {
		return "center-third"
	}
	return "last-third"
}

// nextFirstFourth walks first-fourth through the fourths from the start edge:
// second-fourth, third-fourth, then last-fourth. A last-fourth start jumps to
// second-fourth.
func nextFirstFourth(h thirdFourthHistory) string {
	if h.Valid && h.Action == "first-fourth" {
		switch h.SubPosition {
		case "fourth-start":
			return "second-fourth"
		case "fourth-second":
			return "third-fourth"
		case "fourth-third":
			return "last-fourth"
		}
	} else if h.Valid && h.Action == "last-fourth" && h.SubPosition == "fourth-start" {
		return "second-fourth"
	}
	return "first-fourth"
}

// nextLastFourth walks last-fourth through the fourths from the end edge:
// third-fourth, second-fourth, then first-fourth. A first-fourth end jumps to
// third-fourth.
func nextLastFourth(h thirdFourthHistory) string {
	if h.Valid && h.Action == "last-fourth" {
		switch h.SubPosition {
		case "fourth-end":
			return "third-fourth"
		case "fourth-third":
			return "second-fourth"
		case "fourth-second":
			return "first-fourth"
		}
	} else if h.Valid && h.Action == "first-fourth" && h.SubPosition == "fourth-end" {
		return "third-fourth"
	}
	return "last-fourth"
}

// nextSecondFourth moves second-fourth on to last-three-fourths, or to
// center-half once the three-fourths band has ended.
func nextSecondFourth(h thirdFourthHistory) string {
	if h.Valid && h.Action == "second-fourth" {
		switch h.SubPosition {
		case "fourth-second":
			return "last-three-fourths"
		case "three-end":
			return "center-half"
		}
	}
	return "second-fourth"
}

// nextThirdFourth moves third-fourth on to first-three-fourths, or to center-half
// once the three-fourths band has started.
func nextThirdFourth(h thirdFourthHistory) string {
	if h.Valid && h.Action == "third-fourth" {
		switch h.SubPosition {
		case "fourth-third":
			return "first-three-fourths"
		case "three-start":
			return "center-half"
		}
	}
	return "third-fourth"
}

func isTrackedThirdFourthAction(action string) bool {
	switch action {
	case "first-third", "center-third", "last-third",
		"first-fourth", "second-fourth", "third-fourth", "last-fourth",
		"first-two-thirds", "center-two-thirds", "last-two-thirds",
		"first-three-fourths", "center-three-fourths", "last-three-fourths":
		return true
	default:
		return false
	}
}

func isTrackedCornerThirdAction(action string) bool {
	switch action {
	case "top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third":
		return true
	default:
		return false
	}
}

// cornerThirdPlacement mirrors HorizontalThirdsRepeated's rightward sequence.
// Rectangle repeats only when the requested corner action matches the last
// action; a different request begins at that action's ordinary placement.
func cornerThirdPlacement(action, lastAction, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	order := []string{"top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third"}
	next := action
	if historyValid && lastAction == action {
		for i, subAction := range order {
			if subAction == lastSub {
				next = order[(i+1)%len(order)]
				break
			}
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

func isTrackedCornerSixthAction(action string) bool {
	switch action {
	case "top-left-sixth", "top-right-sixth", "bottom-left-sixth", "bottom-right-sixth":
		return true
	default:
		return false
	}
}

// Rectangle's sixth cells in visual row-major order. Portrait grids are 2x3,
// so the middle row holds top-center-sixth (left) and bottom-center-sixth (right).
var landscapeSixthRepeatOrder = []string{
	"top-left-sixth", "top-center-sixth", "top-right-sixth",
	"bottom-left-sixth", "bottom-center-sixth", "bottom-right-sixth",
}

var portraitSixthRepeatOrder = []string{
	"top-left-sixth", "top-right-sixth", "top-center-sixth",
	"bottom-center-sixth", "bottom-left-sixth", "bottom-right-sixth",
}

// cornerSixthPlacement mirrors SixthsRepeated: left corners step forward through
// the sixth cells, right corners step backward. As with corner thirds, a request
// repeats only when it matches the last action or the last sub-position is its
// own cell; otherwise it begins at its ordinary cell.
func cornerSixthPlacement(action, lastAction, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	order := landscapeSixthRepeatOrder
	if bounds.Width <= bounds.Height {
		order = portraitSixthRepeatOrder
	}
	step := 1
	if action == "top-right-sixth" || action == "bottom-right-sixth" {
		step = -1
	}
	next := action
	if historyValid && (lastAction == action || lastSub == action) {
		for i, name := range order {
			if name == lastSub {
				next = order[(i+step+len(order))%len(order)]
				break
			}
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

func isTrackedCenterSixthAction(action string) bool {
	return action == "top-center-sixth" || action == "bottom-center-sixth"
}

// twoSixthsRect returns the compound two-sixths sub-position named by name.
// Landscape takes two thirds of the width and half the height; portrait takes
// half the width and two thirds of the height. Right and bottom variants are
// anchored to the far edge, as upstream does.
func twoSixthsRect(name string, bounds Rect) Rect {
	width, height := math.Floor(bounds.Width*2/3), math.Floor(bounds.Height/2)
	if bounds.Width <= bounds.Height {
		width, height = math.Floor(bounds.Width/2), math.Floor(bounds.Height*2/3)
	}
	r := Rect{X: bounds.X, Y: bounds.Y, Width: width, Height: height}
	switch name {
	case "top-right-two-sixths":
		r.X = bounds.EndX() - width
	case "bottom-left-two-sixths":
		r.Y = bounds.EndY() - height
	case "bottom-right-two-sixths":
		r.X = bounds.EndX() - width
		r.Y = bounds.EndY() - height
	}
	return r
}

// centerSixthPlacement mirrors Rectangle's TopCenterSixthCalculation and
// BottomCenterSixthCalculation. Only the last applied sub-position and the
// orientation of bounds decide the result; the requested action does not
// matter beyond choosing the family. Repeats require a valid history entry,
// otherwise the ordinary center cell is placed.
func centerSixthPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	portrait := bounds.Width <= bounds.Height
	next := action
	if historyValid {
		switch action {
		case "top-center-sixth":
			switch {
			case lastSub == "top-center-sixth" && portrait:
				next = "bottom-left-two-sixths"
			case lastSub == "top-center-sixth":
				next = "top-right-two-sixths"
			case lastSub == "top-right-two-sixths" && !portrait:
				next = "top-left-two-sixths"
			case lastSub == "bottom-left-two-sixths" && portrait:
				next = "top-left-two-sixths"
			}
		case "bottom-center-sixth":
			switch {
			case lastSub == "bottom-center-sixth":
				next = "bottom-right-two-sixths"
			case lastSub == "bottom-right-two-sixths" && !portrait:
				next = "bottom-left-two-sixths"
			case lastSub == "bottom-right-two-sixths" && portrait:
				next = "top-right-two-sixths"
			}
		}
	}
	switch next {
	case "top-left-two-sixths", "top-right-two-sixths", "bottom-left-two-sixths", "bottom-right-two-sixths":
		return twoSixthsRect(next, bounds), next
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

func thirdFourthSubPosition(action string) string {
	switch action {
	case "first-third":
		return "third-start"
	case "center-third":
		return "third-middle"
	case "last-third":
		return "third-end"
	case "first-fourth":
		return "fourth-start"
	case "second-fourth":
		return "fourth-second"
	case "third-fourth":
		return "fourth-third"
	case "last-fourth":
		return "fourth-end"
	case "first-two-thirds":
		return "two-start"
	case "last-two-thirds":
		return "two-end"
	case "first-three-fourths":
		return "three-start"
	case "last-three-fourths":
		return "three-end"
	case "center-half":
		return "center-half"
	default:
		return ""
	}
}

var gridEighthRepeatOrder = []string{
	"top-left-eighth", "top-center-left-eighth", "top-center-right-eighth", "top-right-eighth",
	"bottom-left-eighth", "bottom-center-left-eighth", "bottom-center-right-eighth", "bottom-right-eighth",
}

var gridNinthRepeatOrder = []string{
	"top-left-ninth", "top-center-ninth", "top-right-ninth",
	"middle-left-ninth", "middle-center-ninth", "middle-right-ninth",
	"bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth",
}

var gridTwelfthRepeatOrder = []string{
	"top-left-twelfth", "top-center-left-twelfth", "top-center-right-twelfth", "top-right-twelfth",
	"middle-left-twelfth", "middle-center-left-twelfth", "middle-center-right-twelfth", "middle-right-twelfth",
	"bottom-left-twelfth", "bottom-center-left-twelfth", "bottom-center-right-twelfth", "bottom-right-twelfth",
}

var gridSixteenthRepeatOrder = []string{
	"top-left-sixteenth", "top-center-left-sixteenth", "top-center-right-sixteenth", "top-right-sixteenth",
	"upper-middle-left-sixteenth", "upper-middle-center-left-sixteenth", "upper-middle-center-right-sixteenth", "upper-middle-right-sixteenth",
	"lower-middle-left-sixteenth", "lower-middle-center-left-sixteenth", "lower-middle-center-right-sixteenth", "lower-middle-right-sixteenth",
	"bottom-left-sixteenth", "bottom-center-left-sixteenth", "bottom-center-right-sixteenth", "bottom-right-sixteenth",
}

var verticalSixthRepeatOrder = []string{
	"first-vertical-sixth", "second-vertical-sixth", "third-vertical-sixth",
	"fourth-vertical-sixth", "fifth-vertical-sixth", "last-vertical-sixth",
}

var verticalEighthRepeatOrder = []string{
	"first-vertical-eighth", "second-vertical-eighth", "third-vertical-eighth", "fourth-vertical-eighth",
	"fifth-vertical-eighth", "sixth-vertical-eighth", "seventh-vertical-eighth", "last-vertical-eighth",
}

func isTrackedVerticalBandAction(action string) bool {
	return action == "first-vertical-sixth" || action == "last-vertical-sixth" ||
		action == "first-vertical-eighth" || action == "last-vertical-eighth"
}

// isVerticalSixthAction reports whether action is one of the six vertical
// sixths. With verticalSixthsCycleTwelfths every one of them repeats.
func isVerticalSixthAction(action string) bool {
	return slices.Contains(verticalSixthRepeatOrder, action)
}

// The placements inside a vertical sixth that upstream's
// VerticalSixthPlacement names (#1968): the whole sixth, then the half nearest
// the leading edge (the top of a column, the left of a row), then the trailing
// half. The sub-position of a half is the sixth's name with one of these
// suffixes; the whole sixth's is its bare name.
const (
	verticalSixthLeadingSuffix  = ":leading"
	verticalSixthTrailingSuffix = ":trailing"
)

// verticalSixthSubPosition splits a vertical sixth sub-position into the
// sixth's ordinal and its placement suffix ("" for the whole sixth). ok is
// false for any other sub-position.
func verticalSixthSubPosition(sub string) (ordinal int, suffix string, ok bool) {
	name := sub
	for _, sfx := range []string{verticalSixthLeadingSuffix, verticalSixthTrailingSuffix} {
		if base, found := strings.CutSuffix(sub, sfx); found {
			name, suffix = base, sfx
			break
		}
	}
	ordinal = slices.Index(verticalSixthRepeatOrder, name)
	return ordinal, suffix, ordinal >= 0
}

// verticalSixthRect ports VerticalSixthCalculation.columnRect and rowRect in
// top-left coordinates: the whole sixth of bounds, or one of its halves. On a
// landscape frame the sixth is a full-height column whose top half gets the
// floor of its height and whose bottom half the remainder; on a portrait or
// square frame it is a full-width row whose left half gets the floor of its
// width and whose right half the remainder, so the halves always meet.
func verticalSixthRect(window, bounds Rect, ordinal int, suffix string) Rect {
	d, _ := LookupAction(verticalSixthRepeatOrder[ordinal])
	r := placeOn(window, bounds, d)
	if suffix == "" {
		return r
	}
	if bounds.Width > bounds.Height {
		top := math.Floor(r.Height / 2)
		if suffix == verticalSixthLeadingSuffix {
			r.Height = top
		} else {
			r.Y += top
			r.Height -= top
		}
		return r
	}
	left := math.Floor(r.Width / 2)
	if suffix == verticalSixthLeadingSuffix {
		r.Width = left
	} else {
		r.X += left
		r.Width -= left
	}
	return r
}

// verticalSixthCyclePlacement ports the verticalSixthsCycleTwelfths branch of
// VerticalSixthCalculation.calculateRect: a repeat of the same vertical sixth
// steps the sixth it last placed through the whole sixth, its leading half and
// its trailing half. Without a valid repeat it places the requested sixth whole.
func verticalSixthCyclePlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	ordinal, suffix, ok := verticalSixthSubPosition(lastSub)
	if !historyValid || !ok {
		ordinal, suffix = slices.Index(verticalSixthRepeatOrder, action), ""
	} else {
		switch suffix {
		case "":
			suffix = verticalSixthLeadingSuffix
		case verticalSixthLeadingSuffix:
			suffix = verticalSixthTrailingSuffix
		default:
			suffix = ""
		}
	}
	return verticalSixthRect(window, bounds, ordinal, suffix), verticalSixthRepeatOrder[ordinal] + suffix
}

// verticalBandRepeatPlacement follows Rectangle's special first/last band
// actions: first moves forward through the ordinal band list, last backward.
// A vertical sixth half left by verticalSixthsCycleTwelfths counts as its sixth.
func verticalBandRepeatPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	if ordinal, _, ok := verticalSixthSubPosition(lastSub); ok {
		lastSub = verticalSixthRepeatOrder[ordinal]
	}
	order := verticalSixthRepeatOrder
	if action == "first-vertical-eighth" || action == "last-vertical-eighth" {
		order = verticalEighthRepeatOrder
	}
	step := 1
	if action == "last-vertical-sixth" || action == "last-vertical-eighth" {
		step = -1
	}
	next := action
	if historyValid {
		for i, name := range order {
			if name == lastSub {
				index := (i + step + len(order)) % len(order)
				next = order[index]
				break
			}
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

func isTrackedVerticalThirdAction(action string) bool {
	switch action {
	case "top-vertical-third", "middle-vertical-third", "bottom-vertical-third", "top-vertical-two-thirds", "bottom-vertical-two-thirds":
		return true
	default:
		return false
	}
}

// verticalThirdRepeatPlacement mirrors the pinned top/bottom vertical-third
// calculators. The requested action remains lastAction; the returned layout
// records the sub-action actually applied so cross-request transitions work.
func verticalThirdRepeatPlacement(action, lastAction, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	next := action
	if historyValid {
		switch action {
		case "top-vertical-third":
			if lastAction == action {
				switch lastSub {
				case "top-vertical-third":
					next = "middle-vertical-third"
				case "middle-vertical-third":
					next = "bottom-vertical-third"
				}
			} else if lastAction == "bottom-vertical-third" && lastSub == "top-vertical-third" {
				next = "middle-vertical-third"
			}
		case "bottom-vertical-third":
			if lastAction == action {
				switch lastSub {
				case "middle-vertical-third":
					next = "top-vertical-third"
				case "bottom-vertical-third":
					next = "middle-vertical-third"
				}
			} else if lastAction == "top-vertical-third" && lastSub == "bottom-vertical-third" {
				next = "middle-vertical-third"
			}
		case "top-vertical-two-thirds":
			if lastSub == "top-vertical-two-thirds" {
				next = "bottom-vertical-two-thirds"
			}
		case "bottom-vertical-two-thirds":
			if lastSub == "bottom-vertical-two-thirds" {
				next = "top-vertical-two-thirds"
			}
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

func isTrackedGridAction(order []string, action string) bool {
	for _, name := range order {
		if action == name {
			return true
		}
	}
	return false
}

// gridRepeatPlacement applies the action family's rightward sub-action order.
// The requested action remains the session action; lastSub carries the actual
// grid cell reached by that request's repeats.
func gridRepeatPlacement(order []string, action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	next := action
	if historyValid {
		for i, name := range order {
			if name == lastSub {
				next = order[(i+1)%len(order)]
				break
			}
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}

func gridEighthPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	return gridRepeatPlacement(gridEighthRepeatOrder, action, lastSub, historyValid, window, bounds)
}

func gridNinthPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	return gridRepeatPlacement(gridNinthRepeatOrder, action, lastSub, historyValid, window, bounds)
}

func gridTwelfthPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	return gridRepeatPlacement(gridTwelfthRepeatOrder, action, lastSub, historyValid, window, bounds)
}

func gridSixteenthPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	return gridRepeatPlacement(gridSixteenthRepeatOrder, action, lastSub, historyValid, window, bounds)
}

// subsequentModeResizes mirrors upstream SubsequentExecutionMode.resizes.
func subsequentModeResizes(mode SubsequentExecutionMode) bool {
	return mode == SubsequentResize || mode == SubsequentAcrossAndResize || mode == SubsequentResizeAndCycleQuadrants
}

func isAcrossEdgeThirdFourthAction(action string) bool {
	switch action {
	case "first-third", "last-third", "first-fourth", "last-fourth":
		return true
	default:
		return false
	}
}

// planAcrossThirdFourth traverses the same configured ordered display ring as
// across-monitor halves. First-edge actions move to the previous display at
// its last edge; last-edge actions move to the next display at its first edge.
// currentIndex is the window's display as an index into displays.
func planAcrossThirdFourth(window Rect, displays []Display, currentIndex int, action string, ordering int) (Rect, string) {
	ordered := OrderedDisplaysByX(displays, ordering)
	current := orderedDisplayIndex(displays, ordered, currentIndex)
	step, opposite := 1, "first-third"
	switch action {
	case "first-third":
		step, opposite = -1, "last-third"
	case "last-third":
		opposite = "first-third"
	case "first-fourth":
		step, opposite = -1, "last-fourth"
	case "last-fourth":
		opposite = "first-fourth"
	}
	destination := (current + step + len(ordered)) % len(ordered)
	return placeOn(window, ordered[destination].Visible, mustAction(opposite)), opposite
}
