package snaparea

import (
	"math"
)

// topSixthsSnapArea is TopSixthsCompoundCalculation.
func topSixthsSnapArea(s calc) *Area {
	if s.prior == nil {
		return s.area(ActMaximize)
	}
	prior := s.priorAction()
	f := s.frame
	thirdWidth := math.Floor(f.W / 3)
	if s.loc.X <= f.MinX()+thirdWidth {
		if prior == ActTopLeft || prior == ActTopLeftSixth || prior == ActTopCenterSixth {
			return s.area(ActTopLeftSixth)
		}
	}
	if s.loc.X >= f.MaxX()-thirdWidth {
		if prior == ActTopRight || prior == ActTopRightSixth || prior == ActTopCenterSixth {
			return s.area(ActTopRightSixth)
		}
	}
	if prior == ActTopLeftSixth || prior == ActTopRightSixth || prior == ActTopCenterSixth {
		return s.area(ActTopCenterSixth)
	}
	return s.area(ActMaximize)
}

// bottomSixthsSnapArea is BottomSixthsCompoundCalculation. Without a prior area it
// is the thirds calculation.
func bottomSixthsSnapArea(s calc) *Area {
	if s.prior == nil {
		return thirdsSnapArea(s)
	}
	prior := s.priorAction()
	f := s.frame
	thirdWidth := math.Floor(f.W / 3)
	if s.loc.X <= f.MinX()+thirdWidth {
		if prior == ActBottomLeft || prior == ActBottomLeftSixth || prior == ActBottomCenterSixth {
			return s.area(ActBottomLeftSixth)
		}
	}
	if s.loc.X >= f.MinX()+thirdWidth && s.loc.X <= f.MaxX()-thirdWidth {
		if prior == ActBottomRightSixth || prior == ActBottomLeftSixth || prior == ActBottomCenterSixth {
			return s.area(ActBottomCenterSixth)
		}
	}
	if s.loc.X >= f.MinX()+thirdWidth {
		if prior == ActBottomRight || prior == ActBottomRightSixth || prior == ActBottomCenterSixth {
			return s.area(ActBottomRightSixth)
		}
	}
	return thirdsSnapArea(s)
}

// topEighthsSnapArea is TopEighthsCompoundCalculation. Without a prior area it
// is maximize.
func topEighthsSnapArea(s calc) *Area {
	if s.prior == nil {
		return s.area(ActMaximize)
	}
	prior := s.priorAction()
	f := s.frame
	quarterWidth := math.Floor(f.W / 4)
	if s.loc.X <= f.MinX()+quarterWidth {
		if prior == ActTopLeft || prior == ActTopLeftEighth || prior == ActTopCenterLeftEighth {
			return s.area(ActTopLeftEighth)
		}
	}
	if s.loc.X >= f.MinX()+quarterWidth && s.loc.X <= f.MidX() {
		if prior == ActTopLeftEighth || prior == ActTopCenterLeftEighth || prior == ActTopCenterRightEighth {
			return s.area(ActTopCenterLeftEighth)
		}
	}
	if s.loc.X >= f.MidX() && s.loc.X <= f.MaxX()-quarterWidth {
		if prior == ActTopCenterLeftEighth || prior == ActTopCenterRightEighth || prior == ActTopRightEighth {
			return s.area(ActTopCenterRightEighth)
		}
	}
	if s.loc.X >= f.MaxX()-quarterWidth {
		if prior == ActTopRight || prior == ActTopRightEighth || prior == ActTopCenterRightEighth {
			return s.area(ActTopRightEighth)
		}
	}
	return s.area(ActMaximize)
}

// bottomEighthsSnapArea is BottomEighthsCompoundCalculation. Without a prior area
// it is the thirds calculation.
func bottomEighthsSnapArea(s calc) *Area {
	if s.prior == nil {
		return thirdsSnapArea(s)
	}
	prior := s.priorAction()
	f := s.frame
	quarterWidth := math.Floor(f.W / 4)
	if s.loc.X <= f.MinX()+quarterWidth {
		if prior == ActBottomLeft || prior == ActBottomLeftEighth || prior == ActBottomCenterLeftEighth {
			return s.area(ActBottomLeftEighth)
		}
	}
	if s.loc.X >= f.MinX()+quarterWidth && s.loc.X <= f.MidX() {
		if prior == ActBottomLeftEighth || prior == ActBottomCenterLeftEighth || prior == ActBottomCenterRightEighth {
			return s.area(ActBottomCenterLeftEighth)
		}
	}
	if s.loc.X >= f.MidX() && s.loc.X <= f.MaxX()-quarterWidth {
		if prior == ActBottomCenterLeftEighth || prior == ActBottomCenterRightEighth || prior == ActBottomRightEighth {
			return s.area(ActBottomCenterRightEighth)
		}
	}
	if s.loc.X >= f.MaxX()-quarterWidth {
		if prior == ActBottomRight || prior == ActBottomRightEighth || prior == ActBottomCenterRightEighth {
			return s.area(ActBottomRightEighth)
		}
	}
	return thirdsSnapArea(s)
}
