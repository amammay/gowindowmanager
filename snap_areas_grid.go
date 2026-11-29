package main

import (
	"math"
)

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
