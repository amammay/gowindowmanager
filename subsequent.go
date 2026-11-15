package main

func subsequentModeEnabled(mode SubsequentExecutionMode) bool {
	return mode != "" && mode != SubsequentNone
}

// thirdFourthPlacement applies the supported third/fourth sub-position rules.
// The returned layout action determines the sub-position recorded on success.
func thirdFourthPlacement(action, lastAction, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	next := action
	switch action {
	case "first-third":
		if historyValid && lastAction == "first-third" {
			switch lastSub {
			case "third-start":
				next = "center-third"
			case "third-middle":
				next = "last-third"
			}
		} else if historyValid && lastAction == "last-third" && lastSub == "third-start" {
			next = "center-third"
		}
	case "last-third":
		if historyValid && lastAction == "last-third" {
			switch lastSub {
			case "third-end":
				next = "center-third"
			case "third-middle":
				next = "first-third"
			}
		} else if historyValid && lastAction == "first-third" && lastSub == "third-end" {
			next = "center-third"
		}
	case "first-fourth":
		if historyValid && lastAction == "first-fourth" {
			switch lastSub {
			case "fourth-start":
				next = "second-fourth"
			case "fourth-second":
				next = "third-fourth"
			case "fourth-third":
				next = "last-fourth"
			}
		} else if historyValid && lastAction == "last-fourth" && lastSub == "fourth-start" {
			next = "second-fourth"
		}
	case "last-fourth":
		if historyValid && lastAction == "last-fourth" {
			switch lastSub {
			case "fourth-end":
				next = "third-fourth"
			case "fourth-third":
				next = "second-fourth"
			case "fourth-second":
				next = "first-fourth"
			}
		} else if historyValid && lastAction == "first-fourth" && lastSub == "fourth-end" {
			next = "third-fourth"
		}
	case "second-fourth":
		if historyValid && lastAction == "second-fourth" && lastSub == "fourth-second" {
			next = "last-three-fourths"
		} else if historyValid && lastAction == "second-fourth" && lastSub == "three-end" {
			next = "center-half"
		}
	case "third-fourth":
		if historyValid && lastAction == "third-fourth" && lastSub == "fourth-third" {
			next = "first-three-fourths"
		} else if historyValid && lastAction == "third-fourth" && lastSub == "three-start" {
			next = "center-half"
		}
	case "first-two-thirds":
		if historyValid && lastSub == "two-start" {
			next = "last-two-thirds"
		}
	case "last-two-thirds":
		if historyValid && lastSub == "two-end" {
			next = "first-two-thirds"
		}
	case "first-three-fourths":
		if historyValid && lastSub == "three-start" {
			next = "last-three-fourths"
		}
	case "last-three-fourths":
		if historyValid && lastSub == "three-end" {
			next = "first-three-fourths"
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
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

func isTrackedGridEighthAction(action string) bool {
	for _, name := range gridEighthRepeatOrder {
		if action == name {
			return true
		}
	}
	return false
}

// gridEighthPlacement mirrors Rectangle's EighthsRepeated rightward sequence.
// The requested action remains the session action; lastSub carries the actual
// grid cell reached by that request's repeats.
func gridEighthPlacement(action, lastSub string, historyValid bool, window, bounds Rect) (Rect, string) {
	next := action
	if historyValid {
		for i, name := range gridEighthRepeatOrder {
			if name == lastSub {
				next = gridEighthRepeatOrder[(i+1)%len(gridEighthRepeatOrder)]
				break
			}
		}
	}
	d, _ := LookupAction(next)
	return placeOn(window, bounds, d), next
}
