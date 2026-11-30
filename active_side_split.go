package main

import "math"

// This file ports upstream Rectangle's WindowCalculation/ActiveSideSplitRatios.swift.
// While cooperative corner resize is on, the leading-side split ratio of each
// display is learned from the half placements that succeed there, and the half
// and corner placements on that display use the learned ratio instead of the
// configured horizontalSplitRatio or verticalSplitRatio. With the setting off,
// split_ratio.go's configured ratios apply and nothing is learned.
//
// Upstream keeps one store for the process and resets it lazily when the
// configured percent changes. The Go store is owned by the action session and
// carried across UpdateSettings; the configured percents it compares against
// are passed in on each call, so a changed setting resets the learned values
// on the next lookup, as upstream does.

// splitPercents holds the configured horizontalSplitRatio and verticalSplitRatio, in percent.
type splitPercents struct{ horizontal, vertical float64 }

// splitRatioTolerance is CycleSize.matchingTolerance, which upstream compares
// configured percents with.
const splitRatioTolerance = 0.001

// screenKey identifies a display by its visible frame, rounded to 1/1000 of a
// point. Frames that differ only by floating-point noise share a key, as in
// upstream's ScreenKey.
type screenKey struct{ minX, minY, width, height int }

func newScreenKey(frame Rect) screenKey {
	return screenKey{keyPart(frame.X), keyPart(frame.Y), keyPart(frame.Width), keyPart(frame.Height)}
}

func keyPart(value float64) int { return int(math.Round(value * 1000)) }

// learnedSplit is one display's learned leading-side fractions. A side that has
// not been learned yet falls back to the configured ratio.
type learnedSplit struct {
	horizontal, vertical       float64
	hasHorizontal, hasVertical bool
}

// activeSideSplitRatios is upstream's ActiveSideSplitRatios store.
type activeSideSplitRatios struct {
	ratiosByScreen map[screenKey]learnedSplit
	configured     splitPercents
}

func newActiveSideSplitRatios(configured splitPercents) *activeSideSplitRatios {
	return &activeSideSplitRatios{ratiosByScreen: map[screenKey]learnedSplit{}, configured: configured}
}

// horizontalRatio returns the leading-side fraction for the screen's
// horizontal split: the learned one, else the configured one.
func (a *activeSideSplitRatios) horizontalRatio(screen Rect, cfg splitPercents) float64 {
	a.resetChangedConfiguredDefaults(cfg)
	if learned, ok := a.ratiosByScreen[newScreenKey(screen)]; ok && learned.hasHorizontal {
		return learned.horizontal
	}
	return splitFractionFromPercent(cfg.horizontal)
}

// verticalRatio returns the leading-side fraction for the screen's vertical split.
func (a *activeSideSplitRatios) verticalRatio(screen Rect, cfg splitPercents) float64 {
	a.resetChangedConfiguredDefaults(cfg)
	if learned, ok := a.ratiosByScreen[newScreenKey(screen)]; ok && learned.hasVertical {
		return learned.vertical
	}
	return splitFractionFromPercent(cfg.vertical)
}

// recordSideAction learns the split of a successful left, right, top or bottom
// half placement on screen. target is the placed frame before gaps. The
// trailing sides record the complement of their extent, so a right half
// records the leading share it leaves. Other actions learn nothing.
func (a *activeSideSplitRatios) recordSideAction(action string, target, screen Rect, cfg splitPercents) {
	a.resetChangedConfiguredDefaults(cfg)
	if screen.Width <= 0 || screen.Height <= 0 {
		return
	}
	switch action {
	case "left-half":
		a.setHorizontal(target.Width/screen.Width, screen)
	case "right-half":
		a.setHorizontal(1-target.Width/screen.Width, screen)
	case "top-half":
		a.setVertical(target.Height/screen.Height, screen)
	case "bottom-half":
		a.setVertical(1-target.Height/screen.Height, screen)
	}
}

// recordAchievedCooperativeAction ports ActiveSideSplitRatios.recordAchievedCooperativeAction.
// It learns the split a cooperative placement achieved, from the frame the window
// actually took, rather than from the requested target. achieved and screen are
// top-left frames, the screen being the display's visible frame (the key the
// split lookups use). gap is the window gap; each side of the split boundary
// keeps half of it, as GapCalculation leaves it.
//
// Upstream computes the boundaries in y-up space. The top and bottom boundaries
// reduce to the same ratios in top-left space: a top window's bottom edge plus
// half a gap, measured down from the screen's top, and a bottom window's top edge
// minus half a gap. Corners record both of their sides.
func (a *activeSideSplitRatios) recordAchievedCooperativeAction(action string, achieved, screen Rect, gap float64, cfg splitPercents) {
	a.resetChangedConfiguredDefaults(cfg)
	if achieved.IsNull() || screen.IsNull() || screen.Width <= 0 || screen.Height <= 0 {
		return
	}
	halfGap := math.Max(0, gap) / 2
	leadingX := func(boundary float64) { a.setHorizontal((boundary-screen.X)/screen.Width, screen) }
	leadingY := func(boundary float64) { a.setVertical((boundary-screen.Y)/screen.Height, screen) }
	switch action {
	case "left-half":
		leadingX(achieved.EndX() + halfGap)
	case "right-half":
		leadingX(achieved.X - halfGap)
	case "top-half":
		leadingY(achieved.EndY() + halfGap)
	case "bottom-half":
		leadingY(achieved.Y - halfGap)
	case "top-left":
		leadingX(achieved.EndX() + halfGap)
		leadingY(achieved.EndY() + halfGap)
	case "top-right":
		leadingX(achieved.X - halfGap)
		leadingY(achieved.EndY() + halfGap)
	case "bottom-left":
		leadingX(achieved.EndX() + halfGap)
		leadingY(achieved.Y - halfGap)
	case "bottom-right":
		leadingX(achieved.X - halfGap)
		leadingY(achieved.Y - halfGap)
	}
}

// resetChangedConfiguredDefaults clears the learned ratios of a side whose
// configured percent has changed since the store last saw it.
func (a *activeSideSplitRatios) resetChangedConfiguredDefaults(cfg splitPercents) {
	if math.Abs(cfg.horizontal-a.configured.horizontal) > splitRatioTolerance {
		a.clearSide(true)
		a.configured.horizontal = cfg.horizontal
	}
	if math.Abs(cfg.vertical-a.configured.vertical) > splitRatioTolerance {
		a.clearSide(false)
		a.configured.vertical = cfg.vertical
	}
}

func (a *activeSideSplitRatios) clearSide(horizontal bool) {
	for key, learned := range a.ratiosByScreen {
		if horizontal {
			learned.hasHorizontal = false
		} else {
			learned.hasVertical = false
		}
		if learned.hasHorizontal || learned.hasVertical {
			a.ratiosByScreen[key] = learned
		} else {
			delete(a.ratiosByScreen, key)
		}
	}
}

func (a *activeSideSplitRatios) setHorizontal(ratio float64, screen Rect) {
	key := newScreenKey(screen)
	learned := a.ratiosByScreen[key]
	learned.horizontal, learned.hasHorizontal = normalizedSplit(ratio), true
	a.ratiosByScreen[key] = learned
}

func (a *activeSideSplitRatios) setVertical(ratio float64, screen Rect) {
	key := newScreenKey(screen)
	learned := a.ratiosByScreen[key]
	learned.vertical, learned.hasVertical = normalizedSplit(ratio), true
	a.ratiosByScreen[key] = learned
}

// normalizedSplit clamps a ratio to [0, 1], as upstream's normalized does.
func normalizedSplit(ratio float64) float64 {
	return math.Min(1, math.Max(0, ratio))
}

// configuredSplitPercents returns the session's configured split percents.
func (s *actionSession) configuredSplitPercents() splitPercents {
	return splitPercents{horizontal: s.horizontalSplitPercent, vertical: s.verticalSplitPercent}
}

// sideRatioStore returns the session's learned ratios, creating the store on
// first use with the configured percents as its baseline.
func (s *actionSession) sideRatioStore() *activeSideSplitRatios {
	if s.sideRatios == nil {
		s.sideRatios = newActiveSideSplitRatios(s.configuredSplitPercents())
	}
	return s.sideRatios
}

// splitFor returns the split fractions for a placement on the display whose
// visible frame is visible. With cooperative resize off it is the configured
// split; with it on, each side uses the ratio learned on that display, or the
// configured one when nothing is learned there yet.
func (s *actionSession) splitFor(visible Rect) sideSplit {
	if !s.cooperativeCornerResize {
		return s.sideSplit()
	}
	cfg := s.configuredSplitPercents()
	store := s.sideRatioStore()
	return sideSplit{
		horizontal: validSplitFraction(store.horizontalRatio(visible, cfg)),
		vertical:   validSplitFraction(store.verticalRatio(visible, cfg)),
	}
}
