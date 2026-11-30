package main

// minimumWindowFractions returns the shrink minimum fractions for the
// listener's shrinking actions. Sessions built without settings use 0.25.
func (s *actionSession) minimumWindowFractions() (float64, float64) {
	if !s.minimumWindowConfigured {
		return defaultMinimumWindowFraction, defaultMinimumWindowFraction
	}
	return minimumWindowFraction(s.minimumWindowWidth), minimumWindowFraction(s.minimumWindowHeight)
}

// placeOnDisplay places any single-window action on one display's usable frame.
// It is placeOn with this session's configured almost-maximize fractions (zero
// fields select the 0.9 defaults), its configured shrink minimums for halve-*
// actions, its configured split ratios, its resize steps with the curtain and
// minimum rules, its centered-directional-move policy and its configured specified
// size. A display-transfer replay uses it so the replayed action places exactly as
// a fresh press on that display would.
func (s *actionSession) placeOnDisplay(frame, visible Rect, d ActionDefinition) Rect {
	switch d.kind {
	case kindDisplayNext, kindDisplayPrev, kindDisplayIndex:
		// Only a replay gets here: upstream runs a remembered transfer's rect
		// calculation with no last action, which centers the window.
		return centerOn(frame, visible)
	case kindAlmostMax:
		return almostMaximizeRect(visible, s.almostMaximizeWidth, s.almostMaximizeHeight)
	case kindResize:
		sizeStep, widthStep := s.sizeOffset, s.widthStepSize
		if sizeStep <= 0 {
			sizeStep = resizeStep
		}
		if widthStep <= 0 {
			widthStep = resizeWidthStep
		}
		minW, minH := s.minimumWindowFractions()
		return resizePlacementWithCurtain(resizeRequest{
			Window: frame, Bounds: visible, Action: d.Name,
			SizeStep: sizeStep, WidthStep: widthStep,
			MinWidthFraction: minW, MinHeightFraction: minH,
			Gap:                           s.gapSize,
			Curtain:                       !s.disableResizeCurtain,
			SmallerShrinksMaximizedHeight: s.smallerShrinksMaximizedHeight,
		})
	case kindHalfDouble:
		minW, minH := s.minimumWindowFractions()
		return halfDoublePlacementWithMinimums(frame, visible, d.Name, minW, minH)
	case kindMove:
		if s.resizeOnDirectionalMove {
			return moveWindowResized(frame, visible, d.direction, .5, !s.uncenteredDirectionalMove)
		}
		return moveWindowWithCentering(frame, visible, d.direction, !s.uncenteredDirectionalMove)
	case kindSpecified:
		defaults := DefaultSettings()
		width, height := s.specifiedWidth, s.specifiedHeight
		if width <= 0 {
			width = defaults.SpecifiedWidth
		}
		if height <= 0 {
			height = defaults.SpecifiedHeight
		}
		return specifiedRect(visible, width, height)
	}
	return placeOnSplit(frame, visible, d, s.splitFor(visible))
}

// staticPlacement computes the target for an ordinary placement. Destination-
// independent actions (almost-maximize, resize, halve/double, move-* and
// specified) go through placeOnDisplay on the window's current display, so a
// display-transfer replay of the same action computes the same frame. The
// specified action uses this session's configured size, almost-maximize uses its
// configured fractions, and the larger/smaller resize actions use the configured
// resize steps; zero or non-positive fields (sessions built without settings) fall
// back to the defaults. The shrinking resize and halve-* actions reject results
// below the configured minimum fractions. double-* actions are unaffected by the
// minimums, and halve/double actions are unaffected by the resize steps. The
// curtainChangeSize and smallerShrinksMaximizedHeight settings control edge
// pinning for the resize actions in the same way. The move-* actions use the
// centeredDirectionalMove setting.
func (s *actionSession) staticPlacement(frame Rect, ds []Display, primary int, action string) (Rect, error) {
	d, ok := LookupAction(action)
	if ok && (d.kind == kindDisplayNext || d.kind == kindDisplayPrev || d.kind == kindDisplayIndex) {
		if target, _, moved := s.displayMoveTarget(d, frame, ds, primary, false); moved {
			return target, nil
		}
	}
	if ok && (d.kind == kindAlmostMax || d.kind == kindResize || d.kind == kindHalfDouble || d.kind == kindMove || d.kind == kindSpecified) {
		return s.placeOnDisplay(frame, s.selectedVisibleFrame(frame, ds, primary), d), nil
	}
	if ok && s.halvesPreserveOtherAxisSize && isHalf(d.Name) {
		visible := s.selectedVisibleFrame(frame, ds, primary)
		if target, _, preserved := halvesPreserveOtherAxisRectSplit(frame, visible, d.Name, s.halvesPreserveSettings(visible)); preserved {
			return target, nil
		}
	}
	return placementWithCurrentDisplaySplit(frame, ds, s.currentDisplay(frame, ds, primary), action, s.screensOrderedByX, s.displayTolerance(), s.splitFor)
}

// placementDisplays returns the displays a placement acts on: ds with the
// session's screen edge gaps applied, todo reserved and, unless the placement is a
// center one that ignores the Stage Manager strip, the strip reserved. It also records the
// display under the cursor for the placement, which a drag-to-snap placement
// overrides. It returns errNoDisplays when there are no displays. performWindow
// and the drag-snap preview both use it, so the preview computes the same
// usable frames as the commit.
func (s *actionSession) placementDisplays(ds []Display, primary int, todo todoReservation, center bool) ([]Display, error) {
	gaps := s.edgeGaps.forPlacement(center)
	gaps.Todo = todo
	ds = applyScreenEdgeGaps(ds, primary, gaps)
	s.resolveCursorDisplay(ds)
	if len(ds) == 0 {
		return nil, errNoDisplays
	}
	return ds, nil
}

func (s *actionSession) selectedVisibleFrame(frame Rect, ds []Display, primary int) Rect {
	return ds[s.currentDisplay(frame, ds, primary)].Visible
}

// overlapOffsetTarget applies the cyclingOverlapOffset setting to target, the
// gapped placement on the display it lands on. It returns target unchanged when
// the setting is off, the session has no window list, or the focused window's
// identifier or the window list cannot be read; upstream likewise does nothing
// without the focused window's identifier.
func (s *actionSession) overlapOffsetTarget(w historyWindow, target Rect, ds []Display, primary int) Rect {
	if !s.cyclingOverlapOffset || s.overlapNative == nil || len(ds) == 0 {
		return target
	}
	id, err := s.overlapNative.WindowID(w)
	if err != nil {
		return target
	}
	listed, err := s.overlapNative.Windows()
	if err != nil {
		if s.logf != nil {
			s.logf("overlap offset skipped: %v", err)
		}
		return target
	}
	windows := make([]overlapWindow, len(listed))
	for i, window := range listed {
		windows[i] = overlapWindow{ID: window.ID, Frame: window.Frame}
	}
	screen := ds[BestDisplay(target, ds, primary)].Visible
	return applyOverlapOffset(target, id, true, screen, windows, ds[primary].Frame.EndY(), s.stackOffsetSize, s.stackMaxCascade)
}
