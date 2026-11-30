package snaparea

// Project action names for every WindowAction the resolver can return. The
// comment gives the upstream WindowAction case.
const (
	ActTopLeft                 = "top-left"                   // topLeft
	ActTopRight                = "top-right"                  // topRight
	ActBottomLeft              = "bottom-left"                // bottomLeft
	ActBottomRight             = "bottom-right"               // bottomRight
	ActMaximize                = "maximize"                   // maximize
	ActLeftHalf                = "left-half"                  // leftHalf
	ActRightHalf               = "right-half"                 // rightHalf
	ActTopHalf                 = "top-half"                   // topHalf
	ActBottomHalf              = "bottom-half"                // bottomHalf
	ActFirstThird              = "first-third"                // firstThird
	ActCenterThird             = "center-third"               // centerThird
	ActLastThird               = "last-third"                 // lastThird
	ActFirstTwoThirds          = "first-two-thirds"           // firstTwoThirds
	ActLastTwoThirds           = "last-two-thirds"            // lastTwoThirds
	ActFirstFourth             = "first-fourth"               // firstFourth
	ActSecondFourth            = "second-fourth"              // secondFourth
	ActThirdFourth             = "third-fourth"               // thirdFourth
	ActLastFourth              = "last-fourth"                // lastFourth
	ActFirstThreeFourths       = "first-three-fourths"        // firstThreeFourths
	ActCenterHalf              = "center-half"                // centerHalf
	ActLastThreeFourths        = "last-three-fourths"         // lastThreeFourths
	ActTopLeftSixth            = "top-left-sixth"             // topLeftSixth
	ActTopCenterSixth          = "top-center-sixth"           // topCenterSixth
	ActTopRightSixth           = "top-right-sixth"            // topRightSixth
	ActBottomLeftSixth         = "bottom-left-sixth"          // bottomLeftSixth
	ActBottomCenterSixth       = "bottom-center-sixth"        // bottomCenterSixth
	ActBottomRightSixth        = "bottom-right-sixth"         // bottomRightSixth
	ActTopLeftEighth           = "top-left-eighth"            // topLeftEighth
	ActTopCenterLeftEighth     = "top-center-left-eighth"     // topCenterLeftEighth
	ActTopCenterRightEighth    = "top-center-right-eighth"    // topCenterRightEighth
	ActTopRightEighth          = "top-right-eighth"           // topRightEighth
	ActBottomLeftEighth        = "bottom-left-eighth"         // bottomLeftEighth
	ActBottomCenterLeftEighth  = "bottom-center-left-eighth"  // bottomCenterLeftEighth
	ActBottomCenterRightEighth = "bottom-center-right-eighth" // bottomCenterRightEighth
	ActBottomRightEighth       = "bottom-right-eighth"        // bottomRightEighth
	ActLeftTodo                = "left-todo"                  // leftTodo
	ActRightTodo               = "right-todo"                 // rightTodo
)

// ActionNames lists every action name the resolver can return: the 37 names
// above that snap areas use, in the order the resolver's cases use them. The
// caller checks each one against its catalogue.
func ActionNames() []string {
	return []string{
		ActTopLeft, ActTopRight, ActBottomLeft, ActBottomRight, ActMaximize,
		ActLeftHalf, ActRightHalf, ActTopHalf, ActBottomHalf,
		ActFirstThird, ActCenterThird, ActLastThird, ActFirstTwoThirds, ActLastTwoThirds,
		ActFirstFourth, ActSecondFourth, ActThirdFourth, ActLastFourth,
		ActFirstThreeFourths, ActCenterHalf, ActLastThreeFourths,
		ActTopLeftSixth, ActTopCenterSixth, ActTopRightSixth,
		ActBottomLeftSixth, ActBottomCenterSixth, ActBottomRightSixth,
		ActTopLeftEighth, ActTopCenterLeftEighth, ActTopCenterRightEighth, ActTopRightEighth,
		ActBottomLeftEighth, ActBottomCenterLeftEighth, ActBottomCenterRightEighth, ActBottomRightEighth,
		ActLeftTodo, ActRightTodo,
	}
}
