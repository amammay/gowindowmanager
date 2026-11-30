package snaparea

import (
	"math"
)

// CompoundArea is upstream's CompoundSnapArea with the same raw values. Zero
// is not a compound and means "none" in Config.
type CompoundArea int

const (
	CompoundLeftTopBottomHalf       CompoundArea = -2
	CompoundRightTopBottomHalf      CompoundArea = -3
	CompoundThirds                  CompoundArea = -4
	CompoundPortraitThirdsSide      CompoundArea = -5
	CompoundHalves                  CompoundArea = -6
	CompoundTopSixths               CompoundArea = -7
	CompoundBottomSixths            CompoundArea = -8
	CompoundFourths                 CompoundArea = -9
	CompoundPortraitTopBottomHalves CompoundArea = -10
	CompoundTopEighths              CompoundArea = -11
	CompoundBottomEighths           CompoundArea = -12
)

// CompatibleDirectionals mirrors CompoundSnapArea.CompatibleDirectionals.
func (c CompoundArea) CompatibleDirectionals() []Directional {
	switch c {
	case CompoundLeftTopBottomHalf:
		return []Directional{DirLeft}
	case CompoundRightTopBottomHalf:
		return []Directional{DirRight}
	case CompoundThirds, CompoundHalves, CompoundFourths:
		return []Directional{DirTop, DirBottom}
	case CompoundPortraitThirdsSide, CompoundPortraitTopBottomHalves:
		return []Directional{DirLeft, DirRight}
	case CompoundTopSixths, CompoundTopEighths:
		return []Directional{DirTop}
	case CompoundBottomSixths, CompoundBottomEighths:
		return []Directional{DirBottom}
	}
	return nil
}

// CompatibleOrientations mirrors CompoundSnapArea.compatibleOrientation.
func (c CompoundArea) CompatibleOrientations() []Orientation {
	switch c {
	case CompoundLeftTopBottomHalf, CompoundRightTopBottomHalf, CompoundHalves:
		return []Orientation{OrientationPortrait, OrientationLandscape}
	case CompoundPortraitThirdsSide, CompoundPortraitTopBottomHalves:
		return []Orientation{OrientationPortrait}
	case CompoundThirds, CompoundTopSixths, CompoundBottomSixths, CompoundFourths, CompoundTopEighths, CompoundBottomEighths:
		return []Orientation{OrientationLandscape}
	}
	return nil
}

// calc is the input to one compound calculation. screen is the index of the
// frame in the caller's screens slice.
type calc struct {
	loc    Point
	screen int
	frame  Frame
	dir    Directional
	prior  *Area
	opts   Options
}

func (s calc) area(action string) *Area {
	return &Area{Screen: s.screen, Directional: s.dir, Action: action}
}

// priorAction returns the prior action, or "" when there is no prior area.
func (s calc) priorAction() string {
	if s.prior == nil {
		return ""
	}
	return s.prior.Action
}

// Area runs the calculation for c, as CompoundSnapArea.calculation does.
func (c CompoundArea) Area(s calc) *Area {
	switch c {
	case CompoundLeftTopBottomHalf:
		return leftTopBottomHalfSnapArea(s, OptBottomLeftShort, OptTopLeftShort, ActLeftHalf)
	case CompoundRightTopBottomHalf:
		return leftTopBottomHalfSnapArea(s, OptBottomRightShort, OptTopRightShort, ActRightHalf)
	case CompoundThirds:
		return thirdsSnapArea(s)
	case CompoundPortraitThirdsSide:
		return portraitThirdsSideSnapArea(s)
	case CompoundHalves:
		return halvesSnapArea(s)
	case CompoundTopSixths:
		return topSixthsSnapArea(s)
	case CompoundBottomSixths:
		return bottomSixthsSnapArea(s)
	case CompoundFourths:
		return fourthsSnapArea(s)
	case CompoundPortraitTopBottomHalves:
		return topBottomHalvesSnapArea(s)
	case CompoundTopEighths:
		return topEighthsSnapArea(s)
	case CompoundBottomEighths:
		return bottomEighthsSnapArea(s)
	}
	return nil
}

// thirdsSnapArea is ThirdsCompoundCalculation.
func thirdsSnapArea(s calc) *Area {
	f := s.frame
	thirdWidth := math.Floor(f.W / 3)
	if s.loc.X <= f.MinX()+thirdWidth {
		return s.area(ActFirstThird)
	}
	if s.loc.X >= f.MinX()+thirdWidth && s.loc.X <= f.MaxX()-thirdWidth {
		return s.area(centerOrTwoThirds(s.priorAction()))
	}
	if s.loc.X >= f.MinX()+thirdWidth {
		return s.area(ActLastThird)
	}
	return nil
}

// centerOrTwoThirds picks the middle-third action from the prior Action: a
// first or last third grows into two thirds toward the center.
func centerOrTwoThirds(prior string) string {
	switch prior {
	case ActFirstThird, ActFirstTwoThirds:
		return ActFirstTwoThirds
	case ActLastThird, ActLastTwoThirds:
		return ActLastTwoThirds
	}
	return ActCenterThird
}

// portraitThirdsSideSnapArea is PortraitSideThirdsCompoundCalculation.
func portraitThirdsSideSnapArea(s calc) *Area {
	f := s.frame
	thirdHeight := math.Floor(f.H / 3)
	if half := portraitShortEdgeHalf(s); half != nil {
		return half
	}

	if s.loc.Y >= f.MinY() && s.loc.Y <= f.MinY()+thirdHeight {
		return s.area(ActLastThird)
	}
	if s.loc.Y >= f.MinY()+thirdHeight && s.loc.Y <= f.MaxY()-thirdHeight {
		return s.area(centerOrTwoThirds(s.priorAction()))
	}
	if s.loc.Y >= f.MinY()+thirdHeight && s.loc.Y <= f.MaxY() {
		return s.area(ActFirstThird)
	}
	return nil
}

// leftTopBottomHalfSnapArea is LeftTopBottomHalfCalculation and
// RightTopBottomHalfCalculation. bottomOpt and topOpt are the short-edge options
// that suppress the bottom and top halves; sideAction is the side half.
func leftTopBottomHalfSnapArea(s calc, bottomOpt, topOpt Option, sideAction string) *Area {
	if half := shortEdgeHalf(s, bottomOpt, topOpt); half != nil {
		return half
	}
	return s.area(sideAction)
}

// shortEdgeHalf is the bottom or top half at the short ends of a side edge, or
// nil away from both ends and where the end's option is ignored.
func shortEdgeHalf(s calc, bottomOpt, topOpt Option) *Area {
	f := s.frame
	o := s.opts
	if s.loc.Y <= f.MinY()+o.MarginBottom+o.ShortEdgeSize && !o.Ignored.contains(bottomOpt) {
		return s.area(ActBottomHalf)
	}
	if s.loc.Y >= f.MaxY()-o.MarginTop-o.ShortEdgeSize && !o.Ignored.contains(topOpt) {
		return s.area(ActTopHalf)
	}
	return nil
}

// portraitShortEdgeHalf is shortEdgeHalf with the options of the side that the
// point is on.
func portraitShortEdgeHalf(s calc) *Area {
	if s.loc.X < s.frame.MidX() {
		return shortEdgeHalf(s, OptBottomLeftShort, OptTopLeftShort)
	}
	return shortEdgeHalf(s, OptBottomRightShort, OptTopRightShort)
}

// halvesSnapArea is LeftRightHalvesCompoundCalculation. The split is at
// MaxX - width/2, which equals MidX, without flooring.
func halvesSnapArea(s calc) *Area {
	if s.loc.X < s.frame.MaxX()-s.frame.W/2 {
		return s.area(ActLeftHalf)
	}
	return s.area(ActRightHalf)
}

// topBottomHalvesSnapArea is TopBottomHalvesCalculation (portraitTopBottomHalves).
func topBottomHalvesSnapArea(s calc) *Area {
	f := s.frame
	halfHeight := math.Floor(f.H / 2)
	if half := portraitShortEdgeHalf(s); half != nil {
		return half
	}
	if s.loc.Y >= f.MinY() && s.loc.Y <= f.MinY()+halfHeight {
		return s.area(ActBottomHalf)
	}
	if s.loc.Y > f.MinY()+halfHeight && s.loc.Y <= f.MaxY() {
		return s.area(ActTopHalf)
	}
	return nil
}

// fourthsSnapArea is FourthsColumnCompoundCalculation.
func fourthsSnapArea(s calc) *Area {
	f := s.frame
	quarterWidth := math.Floor(f.W / 4)
	prior := s.priorAction()

	if s.loc.X <= f.MinX()+quarterWidth {
		return s.area(ActFirstFourth)
	}

	if s.loc.X >= f.MinX()+quarterWidth && s.loc.X <= f.MaxX()-quarterWidth*2 {
		if s.prior != nil {
			if prior == ActFirstFourth || prior == ActFirstThreeFourths {
				return s.area(ActFirstThreeFourths)
			}
			if prior == ActThirdFourth || prior == ActLastThreeFourths || prior == ActCenterHalf {
				return s.area(ActCenterHalf)
			}
		}
		return s.area(ActSecondFourth)
	}

	if s.loc.X >= f.MinX()+quarterWidth*2 && s.loc.X <= f.MaxX()-quarterWidth {
		if s.prior != nil {
			if prior == ActLastFourth || prior == ActLastThreeFourths {
				return s.area(ActLastThreeFourths)
			}
			if prior == ActSecondFourth || prior == ActFirstThreeFourths || prior == ActCenterHalf {
				return s.area(ActCenterHalf)
			}
		}
		return s.area(ActThirdFourth)
	}

	if s.loc.X >= f.MinX()+quarterWidth*2 {
		return s.area(ActLastFourth)
	}
	return nil
}
