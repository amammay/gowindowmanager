package main

// Pure drag-snap area resolver, ported from Rectangle at commit adbc8a0:
//   Rectangle/Snapping/SnapEdgeDetection.swift       (direction at point)
//   Rectangle/Snapping/SnapAreaModel.swift           (default maps, Directional,
//                                                     SnapAreaOption, migrate)
//   Rectangle/Snapping/CompoundSnapArea/*.swift      (CompoundSnapArea and its 11
//                                                     calculations)
//   Rectangle/Snapping/SnappingManager.swift         (snapAreaContainingCursor,
//                                                     directionalLocationOfCursor,
//                                                     and the Todo exception)
//
// Coordinates are upstream's Cocoa space: origin bottom-left, y increasing
// upward. The comparisons, floor() of widths and heights, and midX match the
// Swift line for line. Conversion to this project's top-left Accessibility
// coordinates is left to a later slice. Nothing here reads settings or native
// state; every input arrives through snapAreaOptions and the screen frames.

import "math"

// snapFrame is an NSRect in Cocoa coordinates: X and Y are the bottom-left corner.
type snapFrame struct{ X, Y, W, H float64 }

// snapPoint is an NSPoint in Cocoa coordinates.
type snapPoint struct{ X, Y float64 }

func (f snapFrame) minX() float64 { return f.X }
func (f snapFrame) maxX() float64 { return f.X + f.W }
func (f snapFrame) minY() float64 { return f.Y }
func (f snapFrame) maxY() float64 { return f.Y + f.H }
func (f snapFrame) midX() float64 { return f.X + f.W/2 }

// isLandscape is upstream's CGRect.isLandscape: width strictly greater than height.
func (f snapFrame) isLandscape() bool { return f.W > f.H }

// directional is upstream's Directional. The raw values match upstream; zero
// is not a direction and is used only as "none".
type directional int

const (
	dirTopLeft directional = iota + 1
	dirTop
	dirTopRight
	dirLeft
	dirRight
	dirBottomLeft
	dirBottom
	dirBottomRight
	dirCenter
)

// snapAreaOption is upstream's SnapAreaOption bitmask, with the same bit values.
type snapAreaOption int

const (
	snapOptTop snapAreaOption = 1 << iota
	snapOptBottom
	snapOptLeft
	snapOptRight
	snapOptTopLeft
	snapOptTopRight
	snapOptBottomLeft
	snapOptBottomRight
	snapOptTopLeftShort
	snapOptTopRightShort
	snapOptBottomLeftShort
	snapOptBottomRightShort
)

// allSnapAreaOptions is every bit defined by snapAreaOption: the twelve snap areas.
const allSnapAreaOptions = snapOptBottomRightShort<<1 - 1

// contains reports whether every bit of x is set in o, as OptionSet.contains does.
func (o snapAreaOption) contains(x snapAreaOption) bool { return o&x == x }

// compoundSnapArea is upstream's CompoundSnapArea with the same raw values. Zero
// is not a compound and means "none" in snapAreaConfig.
type compoundSnapArea int

const (
	compoundLeftTopBottomHalf       compoundSnapArea = -2
	compoundRightTopBottomHalf      compoundSnapArea = -3
	compoundThirds                  compoundSnapArea = -4
	compoundPortraitThirdsSide      compoundSnapArea = -5
	compoundHalves                  compoundSnapArea = -6
	compoundTopSixths               compoundSnapArea = -7
	compoundBottomSixths            compoundSnapArea = -8
	compoundFourths                 compoundSnapArea = -9
	compoundPortraitTopBottomHalves compoundSnapArea = -10
	compoundTopEighths              compoundSnapArea = -11
	compoundBottomEighths           compoundSnapArea = -12
)

// displayOrientation is upstream's DisplayOrientation.
type displayOrientation int

const (
	orientationLandscape displayOrientation = iota + 1
	orientationPortrait
)

// compatibleDirectionals mirrors CompoundSnapArea.compatibleDirectionals.
func (c compoundSnapArea) compatibleDirectionals() []directional {
	switch c {
	case compoundLeftTopBottomHalf:
		return []directional{dirLeft}
	case compoundRightTopBottomHalf:
		return []directional{dirRight}
	case compoundThirds, compoundHalves, compoundFourths:
		return []directional{dirTop, dirBottom}
	case compoundPortraitThirdsSide, compoundPortraitTopBottomHalves:
		return []directional{dirLeft, dirRight}
	case compoundTopSixths, compoundTopEighths:
		return []directional{dirTop}
	case compoundBottomSixths, compoundBottomEighths:
		return []directional{dirBottom}
	}
	return nil
}

// compatibleOrientations mirrors CompoundSnapArea.compatibleOrientation.
func (c compoundSnapArea) compatibleOrientations() []displayOrientation {
	switch c {
	case compoundLeftTopBottomHalf, compoundRightTopBottomHalf, compoundHalves:
		return []displayOrientation{orientationPortrait, orientationLandscape}
	case compoundPortraitThirdsSide, compoundPortraitTopBottomHalves:
		return []displayOrientation{orientationPortrait}
	case compoundThirds, compoundTopSixths, compoundBottomSixths, compoundFourths, compoundTopEighths, compoundBottomEighths:
		return []displayOrientation{orientationLandscape}
	}
	return nil
}

// snapAreaConfig is upstream's SnapAreaConfig. Exactly one of compound or action
// is normally set; action wins when both are, as in SnappingManager.
type snapAreaConfig struct {
	compound compoundSnapArea
	action   string
}

// snapArea is upstream's SnapArea. Screen indexes the screens slice that was
// passed to snapAreaContainingCursor, and Action is this project's action name.
type snapArea struct {
	Screen      int
	Directional directional
	Action      string
}

// snapInsets are the snap-edge margins, upstream's NSEdgeInsets.
type snapInsets struct{ Top, Bottom, Left, Right float64 }

// snapAreaOptions carries every input upstream reads from Defaults and from the
// window being dragged. Defaults returns upstream's values.
type snapAreaOptions struct {
	MarginTop, MarginBottom, MarginLeft, MarginRight float64
	CornerSize, ShortEdgeSize, EarlyDistance         float64
	Ignored                                          snapAreaOption
	Landscape, Portrait                              map[directional]snapAreaConfig
	// TodoActive is todo && todoMode && the dragged window is the Todo window.
	TodoActive bool
	TodoSide   todoSide
}

// Project action names for every WindowAction the resolver can return. The
// comment gives the upstream WindowAction case.
const (
	actTopLeft                 = "top-left"                   // topLeft
	actTopRight                = "top-right"                  // topRight
	actBottomLeft              = "bottom-left"                // bottomLeft
	actBottomRight             = "bottom-right"               // bottomRight
	actMaximize                = "maximize"                   // maximize
	actLeftHalf                = "left-half"                  // leftHalf
	actRightHalf               = "right-half"                 // rightHalf
	actTopHalf                 = "top-half"                   // topHalf
	actBottomHalf              = "bottom-half"                // bottomHalf
	actFirstThird              = "first-third"                // firstThird
	actCenterThird             = "center-third"               // centerThird
	actLastThird               = "last-third"                 // lastThird
	actFirstTwoThirds          = "first-two-thirds"           // firstTwoThirds
	actLastTwoThirds           = "last-two-thirds"            // lastTwoThirds
	actFirstFourth             = "first-fourth"               // firstFourth
	actSecondFourth            = "second-fourth"              // secondFourth
	actThirdFourth             = "third-fourth"               // thirdFourth
	actLastFourth              = "last-fourth"                // lastFourth
	actFirstThreeFourths       = "first-three-fourths"        // firstThreeFourths
	actCenterHalf              = "center-half"                // centerHalf
	actLastThreeFourths        = "last-three-fourths"         // lastThreeFourths
	actTopLeftSixth            = "top-left-sixth"             // topLeftSixth
	actTopCenterSixth          = "top-center-sixth"           // topCenterSixth
	actTopRightSixth           = "top-right-sixth"            // topRightSixth
	actBottomLeftSixth         = "bottom-left-sixth"          // bottomLeftSixth
	actBottomCenterSixth       = "bottom-center-sixth"        // bottomCenterSixth
	actBottomRightSixth        = "bottom-right-sixth"         // bottomRightSixth
	actTopLeftEighth           = "top-left-eighth"            // topLeftEighth
	actTopCenterLeftEighth     = "top-center-left-eighth"     // topCenterLeftEighth
	actTopCenterRightEighth    = "top-center-right-eighth"    // topCenterRightEighth
	actTopRightEighth          = "top-right-eighth"           // topRightEighth
	actBottomLeftEighth        = "bottom-left-eighth"         // bottomLeftEighth
	actBottomCenterLeftEighth  = "bottom-center-left-eighth"  // bottomCenterLeftEighth
	actBottomCenterRightEighth = "bottom-center-right-eighth" // bottomCenterRightEighth
	actBottomRightEighth       = "bottom-right-eighth"        // bottomRightEighth
	actLeftTodo                = "left-todo"                  // leftTodo
	actRightTodo               = "right-todo"                 // rightTodo
)

// defaultSnapLandscape is upstream's SnapAreaModel.defaultLandscape.
func defaultSnapLandscape() map[directional]snapAreaConfig {
	return map[directional]snapAreaConfig{
		dirTopLeft:     {action: actTopLeft},
		dirTop:         {action: actMaximize},
		dirTopRight:    {action: actTopRight},
		dirLeft:        {compound: compoundLeftTopBottomHalf},
		dirRight:       {compound: compoundRightTopBottomHalf},
		dirBottomLeft:  {action: actBottomLeft},
		dirBottom:      {compound: compoundThirds},
		dirBottomRight: {action: actBottomRight},
	}
}

// defaultSnapPortrait is upstream's SnapAreaModel.defaultPortrait.
func defaultSnapPortrait() map[directional]snapAreaConfig {
	return map[directional]snapAreaConfig{
		dirTopLeft:     {action: actTopLeft},
		dirTop:         {action: actMaximize},
		dirTopRight:    {action: actTopRight},
		dirLeft:        {compound: compoundPortraitThirdsSide},
		dirRight:       {compound: compoundPortraitThirdsSide},
		dirBottomLeft:  {action: actBottomLeft},
		dirBottom:      {compound: compoundHalves},
		dirBottomRight: {action: actBottomRight},
	}
}

// defaultSnapAreaOptions returns upstream's defaults: 5-point margins, a 20-point
// corner, a 145-point short edge, no early distance, nothing ignored, the
// default maps, and the Todo exception off with the right sidebar side.
func defaultSnapAreaOptions() snapAreaOptions {
	return snapAreaOptions{
		MarginTop: 5, MarginBottom: 5, MarginLeft: 5, MarginRight: 5,
		CornerSize: 20, ShortEdgeSize: 145, EarlyDistance: 0,
		Ignored:   0,
		Landscape: defaultSnapLandscape(),
		Portrait:  defaultSnapPortrait(),
		TodoSide:  todoSideRight,
	}
}

// snapAreaOptionsFor builds the resolver's inputs from the snapping settings.
// The margins, corner and short edge sizes, early distance and ignored mask are
// read directly. Each of the Landscape and Portrait maps is the configured
// landscapeSnapAreas or portraitSnapAreas map, used as it is: upstream runs
// migrate() only when upgrading from a build before version 64, and this project
// has no such history, so a configured map is never migrated. An unconfigured
// map is upstream's default map after migrate(), which applies sixthsSnapArea and
// ignoredSnapAreas as SnapAreaModel.migrate does. The ignored mask is also passed
// through, as the resolver checks it per area. TodoActive and TodoSide are left
// for the caller, which knows the dragged window and the Todo state.
func snapAreaOptionsFor(settings SettingsSnapshot) snapAreaOptions {
	ignored := snapAreaOption(settings.IgnoredSnapAreas)
	migratedLandscape, migratedPortrait := migrateSnapAreas(defaultSnapLandscape(), defaultSnapPortrait(), settings.SixthsSnapArea, ignored)
	landscape, portrait := migratedLandscape, migratedPortrait
	if settings.LandscapeSnapAreas != nil {
		landscape = cloneSnapMap(settings.LandscapeSnapAreas)
	}
	if settings.PortraitSnapAreas != nil {
		portrait = cloneSnapMap(settings.PortraitSnapAreas)
	}
	return snapAreaOptions{
		MarginTop:     settings.SnapEdgeMarginTop,
		MarginBottom:  settings.SnapEdgeMarginBottom,
		MarginLeft:    settings.SnapEdgeMarginLeft,
		MarginRight:   settings.SnapEdgeMarginRight,
		CornerSize:    settings.CornerSnapAreaSize,
		ShortEdgeSize: settings.ShortEdgeSnapAreaSize,
		EarlyDistance: settings.SnapBeforeReachingEdges,
		Ignored:       ignored,
		Landscape:     landscape,
		Portrait:      portrait,
	}
}

// snapCalc is the input to one compound calculation. screen is the index of the
// frame in the caller's screens slice.
type snapCalc struct {
	loc    snapPoint
	screen int
	frame  snapFrame
	dir    directional
	prior  *snapArea
	opts   snapAreaOptions
}

func (s snapCalc) area(action string) *snapArea {
	return &snapArea{Screen: s.screen, Directional: s.dir, Action: action}
}

// priorAction returns the prior action, or "" when there is no prior area.
func (s snapCalc) priorAction() string {
	if s.prior == nil {
		return ""
	}
	return s.prior.Action
}

// snapArea runs the calculation for c, as CompoundSnapArea.calculation does.
func (c compoundSnapArea) snapArea(s snapCalc) *snapArea {
	switch c {
	case compoundLeftTopBottomHalf:
		return leftTopBottomHalfSnapArea(s, snapOptBottomLeftShort, snapOptTopLeftShort, actLeftHalf)
	case compoundRightTopBottomHalf:
		return leftTopBottomHalfSnapArea(s, snapOptBottomRightShort, snapOptTopRightShort, actRightHalf)
	case compoundThirds:
		return thirdsSnapArea(s)
	case compoundPortraitThirdsSide:
		return portraitThirdsSideSnapArea(s)
	case compoundHalves:
		return halvesSnapArea(s)
	case compoundTopSixths:
		return topSixthsSnapArea(s)
	case compoundBottomSixths:
		return bottomSixthsSnapArea(s)
	case compoundFourths:
		return fourthsSnapArea(s)
	case compoundPortraitTopBottomHalves:
		return topBottomHalvesSnapArea(s)
	case compoundTopEighths:
		return topEighthsSnapArea(s)
	case compoundBottomEighths:
		return bottomEighthsSnapArea(s)
	}
	return nil
}

// thirdsSnapArea is ThirdsCompoundCalculation.
func thirdsSnapArea(s snapCalc) *snapArea {
	f := s.frame
	thirdWidth := math.Floor(f.W / 3)
	if s.loc.X <= f.minX()+thirdWidth {
		return s.area(actFirstThird)
	}
	if s.loc.X >= f.minX()+thirdWidth && s.loc.X <= f.maxX()-thirdWidth {
		return s.area(centerOrTwoThirds(s.priorAction()))
	}
	if s.loc.X >= f.minX()+thirdWidth {
		return s.area(actLastThird)
	}
	return nil
}

// centerOrTwoThirds picks the middle-third action from the prior action: a
// first or last third grows into two thirds toward the center.
func centerOrTwoThirds(prior string) string {
	switch prior {
	case actFirstThird, actFirstTwoThirds:
		return actFirstTwoThirds
	case actLastThird, actLastTwoThirds:
		return actLastTwoThirds
	}
	return actCenterThird
}

// portraitThirdsSideSnapArea is PortraitSideThirdsCompoundCalculation.
func portraitThirdsSideSnapArea(s snapCalc) *snapArea {
	f := s.frame
	o := s.opts
	thirdHeight := math.Floor(f.H / 3)
	if s.loc.Y <= f.minY()+o.MarginBottom+o.ShortEdgeSize {
		opt := snapOptBottomRightShort
		if s.loc.X < f.midX() {
			opt = snapOptBottomLeftShort
		}
		if !o.Ignored.contains(opt) {
			return s.area(actBottomHalf)
		}
	}
	if s.loc.Y >= f.maxY()-o.MarginTop-o.ShortEdgeSize {
		opt := snapOptTopRightShort
		if s.loc.X < f.midX() {
			opt = snapOptTopLeftShort
		}
		if !o.Ignored.contains(opt) {
			return s.area(actTopHalf)
		}
	}

	if s.loc.Y >= f.minY() && s.loc.Y <= f.minY()+thirdHeight {
		return s.area(actLastThird)
	}
	if s.loc.Y >= f.minY()+thirdHeight && s.loc.Y <= f.maxY()-thirdHeight {
		return s.area(centerOrTwoThirds(s.priorAction()))
	}
	if s.loc.Y >= f.minY()+thirdHeight && s.loc.Y <= f.maxY() {
		return s.area(actFirstThird)
	}
	return nil
}

// leftTopBottomHalfSnapArea is LeftTopBottomHalfCalculation and
// RightTopBottomHalfCalculation. bottomOpt and topOpt are the short-edge options
// that suppress the bottom and top halves; sideAction is the side half.
func leftTopBottomHalfSnapArea(s snapCalc, bottomOpt, topOpt snapAreaOption, sideAction string) *snapArea {
	f := s.frame
	o := s.opts
	if s.loc.Y <= f.minY()+o.MarginBottom+o.ShortEdgeSize {
		if !o.Ignored.contains(bottomOpt) {
			return s.area(actBottomHalf)
		}
	}
	if s.loc.Y >= f.maxY()-o.MarginTop-o.ShortEdgeSize {
		if !o.Ignored.contains(topOpt) {
			return s.area(actTopHalf)
		}
	}
	return s.area(sideAction)
}

// halvesSnapArea is LeftRightHalvesCompoundCalculation. The split is at
// maxX - width/2, which equals midX, without flooring.
func halvesSnapArea(s snapCalc) *snapArea {
	if s.loc.X < s.frame.maxX()-s.frame.W/2 {
		return s.area(actLeftHalf)
	}
	return s.area(actRightHalf)
}

// topBottomHalvesSnapArea is TopBottomHalvesCalculation (portraitTopBottomHalves).
func topBottomHalvesSnapArea(s snapCalc) *snapArea {
	f := s.frame
	o := s.opts
	halfHeight := math.Floor(f.H / 2)
	if s.loc.Y <= f.minY()+o.MarginBottom+o.ShortEdgeSize {
		opt := snapOptBottomRightShort
		if s.loc.X < f.midX() {
			opt = snapOptBottomLeftShort
		}
		if !o.Ignored.contains(opt) {
			return s.area(actBottomHalf)
		}
	}
	if s.loc.Y >= f.maxY()-o.MarginTop-o.ShortEdgeSize {
		opt := snapOptTopRightShort
		if s.loc.X < f.midX() {
			opt = snapOptTopLeftShort
		}
		if !o.Ignored.contains(opt) {
			return s.area(actTopHalf)
		}
	}
	if s.loc.Y >= f.minY() && s.loc.Y <= f.minY()+halfHeight {
		return s.area(actBottomHalf)
	}
	if s.loc.Y > f.minY()+halfHeight && s.loc.Y <= f.maxY() {
		return s.area(actTopHalf)
	}
	return nil
}

// topSixthsSnapArea is TopSixthsCompoundCalculation.
func topSixthsSnapArea(s snapCalc) *snapArea {
	if s.prior == nil {
		return s.area(actMaximize)
	}
	prior := s.priorAction()
	f := s.frame
	thirdWidth := math.Floor(f.W / 3)
	if s.loc.X <= f.minX()+thirdWidth {
		if prior == actTopLeft || prior == actTopLeftSixth || prior == actTopCenterSixth {
			return s.area(actTopLeftSixth)
		}
	}
	if s.loc.X >= f.maxX()-thirdWidth {
		if prior == actTopRight || prior == actTopRightSixth || prior == actTopCenterSixth {
			return s.area(actTopRightSixth)
		}
	}
	if prior == actTopLeftSixth || prior == actTopRightSixth || prior == actTopCenterSixth {
		return s.area(actTopCenterSixth)
	}
	return s.area(actMaximize)
}

// bottomSixthsSnapArea is BottomSixthsCompoundCalculation. Without a prior area it
// is the thirds calculation.
func bottomSixthsSnapArea(s snapCalc) *snapArea {
	if s.prior == nil {
		return thirdsSnapArea(s)
	}
	prior := s.priorAction()
	f := s.frame
	thirdWidth := math.Floor(f.W / 3)
	if s.loc.X <= f.minX()+thirdWidth {
		if prior == actBottomLeft || prior == actBottomLeftSixth || prior == actBottomCenterSixth {
			return s.area(actBottomLeftSixth)
		}
	}
	if s.loc.X >= f.minX()+thirdWidth && s.loc.X <= f.maxX()-thirdWidth {
		if prior == actBottomRightSixth || prior == actBottomLeftSixth || prior == actBottomCenterSixth {
			return s.area(actBottomCenterSixth)
		}
	}
	if s.loc.X >= f.minX()+thirdWidth {
		if prior == actBottomRight || prior == actBottomRightSixth || prior == actBottomCenterSixth {
			return s.area(actBottomRightSixth)
		}
	}
	return thirdsSnapArea(s)
}

// fourthsSnapArea is FourthsColumnCompoundCalculation.
func fourthsSnapArea(s snapCalc) *snapArea {
	f := s.frame
	quarterWidth := math.Floor(f.W / 4)
	prior := s.priorAction()

	if s.loc.X <= f.minX()+quarterWidth {
		return s.area(actFirstFourth)
	}

	if s.loc.X >= f.minX()+quarterWidth && s.loc.X <= f.maxX()-quarterWidth*2 {
		if s.prior != nil {
			if prior == actFirstFourth || prior == actFirstThreeFourths {
				return s.area(actFirstThreeFourths)
			}
			if prior == actThirdFourth || prior == actLastThreeFourths || prior == actCenterHalf {
				return s.area(actCenterHalf)
			}
		}
		return s.area(actSecondFourth)
	}

	if s.loc.X >= f.minX()+quarterWidth*2 && s.loc.X <= f.maxX()-quarterWidth {
		if s.prior != nil {
			if prior == actLastFourth || prior == actLastThreeFourths {
				return s.area(actLastThreeFourths)
			}
			if prior == actSecondFourth || prior == actFirstThreeFourths || prior == actCenterHalf {
				return s.area(actCenterHalf)
			}
		}
		return s.area(actThirdFourth)
	}

	if s.loc.X >= f.minX()+quarterWidth*2 {
		return s.area(actLastFourth)
	}
	return nil
}

// topEighthsSnapArea is TopEighthsCompoundCalculation. Without a prior area it
// is maximize.
func topEighthsSnapArea(s snapCalc) *snapArea {
	if s.prior == nil {
		return s.area(actMaximize)
	}
	prior := s.priorAction()
	f := s.frame
	quarterWidth := math.Floor(f.W / 4)
	if s.loc.X <= f.minX()+quarterWidth {
		if prior == actTopLeft || prior == actTopLeftEighth || prior == actTopCenterLeftEighth {
			return s.area(actTopLeftEighth)
		}
	}
	if s.loc.X >= f.minX()+quarterWidth && s.loc.X <= f.midX() {
		if prior == actTopLeftEighth || prior == actTopCenterLeftEighth || prior == actTopCenterRightEighth {
			return s.area(actTopCenterLeftEighth)
		}
	}
	if s.loc.X >= f.midX() && s.loc.X <= f.maxX()-quarterWidth {
		if prior == actTopCenterLeftEighth || prior == actTopCenterRightEighth || prior == actTopRightEighth {
			return s.area(actTopCenterRightEighth)
		}
	}
	if s.loc.X >= f.maxX()-quarterWidth {
		if prior == actTopRight || prior == actTopRightEighth || prior == actTopCenterRightEighth {
			return s.area(actTopRightEighth)
		}
	}
	return s.area(actMaximize)
}

// bottomEighthsSnapArea is BottomEighthsCompoundCalculation. Without a prior area
// it is the thirds calculation.
func bottomEighthsSnapArea(s snapCalc) *snapArea {
	if s.prior == nil {
		return thirdsSnapArea(s)
	}
	prior := s.priorAction()
	f := s.frame
	quarterWidth := math.Floor(f.W / 4)
	if s.loc.X <= f.minX()+quarterWidth {
		if prior == actBottomLeft || prior == actBottomLeftEighth || prior == actBottomCenterLeftEighth {
			return s.area(actBottomLeftEighth)
		}
	}
	if s.loc.X >= f.minX()+quarterWidth && s.loc.X <= f.midX() {
		if prior == actBottomLeftEighth || prior == actBottomCenterLeftEighth || prior == actBottomCenterRightEighth {
			return s.area(actBottomCenterLeftEighth)
		}
	}
	if s.loc.X >= f.midX() && s.loc.X <= f.maxX()-quarterWidth {
		if prior == actBottomCenterLeftEighth || prior == actBottomCenterRightEighth || prior == actBottomRightEighth {
			return s.area(actBottomCenterRightEighth)
		}
	}
	if s.loc.X >= f.maxX()-quarterWidth {
		if prior == actBottomRight || prior == actBottomRightEighth || prior == actBottomCenterRightEighth {
			return s.area(actBottomRightEighth)
		}
	}
	return thirdsSnapArea(s)
}

// snapEdgeDirection is SnapEdgeDetection.direction. screens is the full set of
// screen frames, including frame; the early-distance check ignores frame itself.
// The bool is false when the point is not in any snap area of frame.
func snapEdgeDirection(point snapPoint, frame snapFrame, screens []snapFrame, m snapInsets, cornerSize, earlyDistance float64) (directional, bool) {
	// Maximum edges are valid snap targets, so this is inclusive on all sides.
	if !(point.X >= frame.minX() && point.X <= frame.maxX() && point.Y >= frame.minY() && point.Y <= frame.maxY()) {
		return 0, false
	}

	if point.X < frame.minX()+m.Left+cornerSize {
		if point.Y >= frame.maxY()-m.Top-cornerSize {
			return dirTopLeft, true
		}
		if point.Y <= frame.minY()+m.Bottom+cornerSize {
			return dirBottomLeft, true
		}
	}
	if point.X > frame.maxX()-m.Right-cornerSize {
		if point.Y >= frame.maxY()-m.Top-cornerSize {
			return dirTopRight, true
		}
		if point.Y <= frame.minY()+m.Bottom+cornerSize {
			return dirBottomRight, true
		}
	}

	left, right, top, bottom := m.Left, m.Right, m.Top, m.Bottom
	if earlyDistance > 0 {
		// Only an edge candidate needs the neighbor check. Shared edges keep
		// their margin; an unshared edge uses the early distance.
		if !(point.X < frame.minX()+max(left, earlyDistance) ||
			point.X > frame.maxX()-max(right, earlyDistance) ||
			point.Y > frame.maxY()-max(top, earlyDistance) ||
			point.Y < frame.minY()+max(bottom, earlyDistance)) {
			return 0, false
		}
		var neighbors []snapFrame
		for _, n := range screens {
			if n != frame {
				neighbors = append(neighbors, n)
			}
		}
		// A shared edge needs the point within the neighbor's extent along it,
		// so displays of different heights are handled.
		sharesLeft := anyFrame(neighbors, func(n snapFrame) bool {
			return math.Abs(n.maxX()-frame.minX()) <= 1 && point.Y >= n.minY() && point.Y <= n.maxY()
		})
		sharesRight := anyFrame(neighbors, func(n snapFrame) bool {
			return math.Abs(n.minX()-frame.maxX()) <= 1 && point.Y >= n.minY() && point.Y <= n.maxY()
		})
		sharesTop := anyFrame(neighbors, func(n snapFrame) bool {
			return math.Abs(n.minY()-frame.maxY()) <= 1 && point.X >= n.minX() && point.X <= n.maxX()
		})
		sharesBottom := anyFrame(neighbors, func(n snapFrame) bool {
			return math.Abs(n.maxY()-frame.minY()) <= 1 && point.X >= n.minX() && point.X <= n.maxX()
		})
		if !sharesLeft {
			left = earlyDistance
		}
		if !sharesRight {
			right = earlyDistance
		}
		if !sharesTop {
			top = earlyDistance
		}
		if !sharesBottom {
			bottom = earlyDistance
		}
	}

	if point.X < frame.minX()+left {
		return dirLeft, true
	}
	if point.X > frame.maxX()-right {
		return dirRight, true
	}
	if point.Y > frame.maxY()-top {
		return dirTop, true
	}
	if point.Y < frame.minY()+bottom {
		return dirBottom, true
	}
	return 0, false
}

func anyFrame(frames []snapFrame, pred func(snapFrame) bool) bool {
	for _, f := range frames {
		if pred(f) {
			return true
		}
	}
	return false
}

// directionalLocationOfCursor is SnappingManager.directionalLocationOfCursor for
// screens[screen].
func directionalLocationOfCursor(screens []snapFrame, screen int, loc snapPoint, opts snapAreaOptions) (directional, bool) {
	return snapEdgeDirection(loc, screens[screen], screens,
		snapInsets{Top: opts.MarginTop, Bottom: opts.MarginBottom, Left: opts.MarginLeft, Right: opts.MarginRight},
		opts.CornerSize, opts.EarlyDistance)
}

// snapAreaContainingCursor is SnappingManager.snapAreaContainingCursor(priorSnapArea:at:).
// It returns the first screen, in order, whose snap area contains loc, or nil.
// Each screen's config is taken from the landscape or portrait map by its
// orientation. A compound calculation that finds no area returns nil, as upstream
// returns its result directly.
func snapAreaContainingCursor(screens []snapFrame, loc snapPoint, prior *snapArea, opts snapAreaOptions) *snapArea {
	for i, frame := range screens {
		d, ok := directionalLocationOfCursor(screens, i, loc, opts)
		if !ok {
			continue
		}

		if opts.TodoActive {
			if opts.TodoSide == todoSideLeft && d == dirLeft {
				return &snapArea{Screen: i, Directional: d, Action: actLeftTodo}
			}
			if opts.TodoSide == todoSideRight && d == dirRight {
				return &snapArea{Screen: i, Directional: d, Action: actRightTodo}
			}
		}

		var config snapAreaConfig
		if frame.isLandscape() {
			config = opts.Landscape[d]
		} else {
			config = opts.Portrait[d]
		}
		if config.action != "" {
			return &snapArea{Screen: i, Directional: d, Action: config.action}
		}
		if config.compound != 0 {
			return config.compound.snapArea(snapCalc{loc: loc, screen: i, frame: frame, dir: d, prior: prior, opts: opts})
		}
	}
	return nil
}

// migrateSnapAreas is SnapAreaModel.migrate as a pure function. It starts from
// the given landscape and portrait maps, which are not modified, and returns the
// migrated copies. sixths is Defaults.sixthsSnapArea.userEnabled, and ignored is
// the ignoredSnapAreas bitmask.
func migrateSnapAreas(landscape, portrait map[directional]snapAreaConfig, sixths bool, ignored snapAreaOption) (map[directional]snapAreaConfig, map[directional]snapAreaConfig) {
	land := cloneSnapMap(landscape)
	port := cloneSnapMap(portrait)

	if sixths {
		land[dirTop] = snapAreaConfig{compound: compoundTopSixths}
		land[dirBottom] = snapAreaConfig{compound: compoundBottomSixths}
	}

	if ignored <= 0 {
		return land, port
	}

	optionFor := []struct {
		d   directional
		opt snapAreaOption
	}{
		{dirTopLeft, snapOptTopLeft},
		{dirTop, snapOptTop},
		{dirTopRight, snapOptTopRight},
		{dirLeft, snapOptLeft},
		{dirRight, snapOptRight},
		{dirBottomLeft, snapOptBottomLeft},
		{dirBottom, snapOptBottom},
		{dirBottomRight, snapOptBottomRight},
	}
	for _, o := range optionFor {
		if ignored.contains(o.opt) {
			delete(land, o.d)
			delete(port, o.d)
		}
	}

	if ignored.contains(snapOptBottomLeftShort) && ignored.contains(snapOptTopLeftShort) {
		land[dirLeft] = snapAreaConfig{action: actLeftHalf}
	}
	if ignored.contains(snapOptBottomRightShort) && ignored.contains(snapOptTopRightShort) {
		land[dirRight] = snapAreaConfig{action: actRightHalf}
	}
	return land, port
}

func cloneSnapMap(m map[directional]snapAreaConfig) map[directional]snapAreaConfig {
	out := make(map[directional]snapAreaConfig, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
