package main

import (
	"math"
)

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
	thirdHeight := math.Floor(f.H / 3)
	if half := portraitShortEdgeHalf(s); half != nil {
		return half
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
	if half := shortEdgeHalf(s, bottomOpt, topOpt); half != nil {
		return half
	}
	return s.area(sideAction)
}

// shortEdgeHalf is the bottom or top half at the short ends of a side edge, or
// nil away from both ends and where the end's option is ignored.
func shortEdgeHalf(s snapCalc, bottomOpt, topOpt snapAreaOption) *snapArea {
	f := s.frame
	o := s.opts
	if s.loc.Y <= f.minY()+o.MarginBottom+o.ShortEdgeSize && !o.Ignored.contains(bottomOpt) {
		return s.area(actBottomHalf)
	}
	if s.loc.Y >= f.maxY()-o.MarginTop-o.ShortEdgeSize && !o.Ignored.contains(topOpt) {
		return s.area(actTopHalf)
	}
	return nil
}

// portraitShortEdgeHalf is shortEdgeHalf with the options of the side that the
// point is on.
func portraitShortEdgeHalf(s snapCalc) *snapArea {
	if s.loc.X < s.frame.midX() {
		return shortEdgeHalf(s, snapOptBottomLeftShort, snapOptTopLeftShort)
	}
	return shortEdgeHalf(s, snapOptBottomRightShort, snapOptTopRightShort)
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
	halfHeight := math.Floor(f.H / 2)
	if half := portraitShortEdgeHalf(s); half != nil {
		return half
	}
	if s.loc.Y >= f.minY() && s.loc.Y <= f.minY()+halfHeight {
		return s.area(actBottomHalf)
	}
	if s.loc.Y > f.minY()+halfHeight && s.loc.Y <= f.maxY() {
		return s.area(actTopHalf)
	}
	return nil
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
