package main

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
