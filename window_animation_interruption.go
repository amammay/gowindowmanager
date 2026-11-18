package main

// Port of upstream Rectangle/WindowAnimation/WindowAnimationInterruptionPolicy.swift.
// Only the pure decisions are ported. The Mission Control detection,
// WindowAnimationInterruptionPolicy.missionControlActive, queries the Dock through
// Accessibility and is left to the runtime, which passes the result in as a bool.
// No coordinates are involved.

// winAnimAXGroupRole is kAXGroupRole.
const winAnimAXGroupRole = "AXGroup"

// winAnimIsMissionControlElement ports WindowAnimationInterruptionPolicy.isMissionControlElement.
// The identifier, not the localized title, marks Mission Control's group. An empty
// string never matches, which stands in for upstream's nil.
func winAnimIsMissionControlElement(role, identifier string) bool {
	return role == winAnimAXGroupRole && identifier == "mc"
}

// winAnimShouldCancel ports WindowAnimationInterruptionPolicy.shouldCancel. An
// animation is cancelled when a different application became active. With no
// activated process, it is not.
func winAnimShouldCancel(activatedPID *int32, targetPID int32) bool {
	if activatedPID == nil {
		return false
	}
	return *activatedPID != targetPID
}
