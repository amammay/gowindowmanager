// Package winanim is the window animation model: easing curves, pacing, the
// placement and settlement state machines, the direct animator core and its
// window element, and the Animator that owns one motion per window. It has no
// platform dependencies; the caller supplies the window element and the clock,
// so tests drive it with a fake window and a manual clock.
package winanim
