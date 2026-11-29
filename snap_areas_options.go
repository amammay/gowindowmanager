package main

// defaultSnapLandscape is upstream's SnapAreaModel.defaultLandscape.
func defaultSnapLandscape() map[directional]snapAreaConfig {
	return map[directional]snapAreaConfig{
		dirTopLeft:     {action: actTopLeft},
		dirTop:         {action: actMaximize},
		dirTopRight:    {action: actTopRight},
		dirLeft:        {compound: compoundLeftTopBottomHalf},
		dirRight:       {compound: compoundRightTopBottomHalf},
		dirBottomLeft:  {action: actBottomLeft},
		dirBottom:      {compound: compoundThirds},
		dirBottomRight: {action: actBottomRight},
	}
}

// defaultSnapPortrait is upstream's SnapAreaModel.defaultPortrait.
func defaultSnapPortrait() map[directional]snapAreaConfig {
	return map[directional]snapAreaConfig{
		dirTopLeft:     {action: actTopLeft},
		dirTop:         {action: actMaximize},
		dirTopRight:    {action: actTopRight},
		dirLeft:        {compound: compoundPortraitThirdsSide},
		dirRight:       {compound: compoundPortraitThirdsSide},
		dirBottomLeft:  {action: actBottomLeft},
		dirBottom:      {compound: compoundHalves},
		dirBottomRight: {action: actBottomRight},
	}
}

// defaultSnapAreaOptions returns upstream's defaults: 5-point margins, a 20-point
// corner, a 145-point short edge, no early distance, nothing ignored, the
// default maps, and the Todo exception off with the right sidebar side.
func defaultSnapAreaOptions() snapAreaOptions {
	return snapAreaOptions{
		MarginTop: 5, MarginBottom: 5, MarginLeft: 5, MarginRight: 5,
		CornerSize: 20, ShortEdgeSize: 145, EarlyDistance: 0,
		Ignored:   0,
		Landscape: defaultSnapLandscape(),
		Portrait:  defaultSnapPortrait(),
		TodoSide:  todoSideRight,
	}
}

// snapAreaOptionsFor builds the resolver's inputs from the snapping settings.
// The margins, corner and short edge sizes, early distance and ignored mask are
// read directly. Each of the Landscape and Portrait maps is the configured
// landscapeSnapAreas or portraitSnapAreas map, used as it is: upstream runs
// migrate() only when upgrading from a build before version 64, and this project
// has no such history, so a configured map is never migrated. An unconfigured
// map is upstream's default map after migrate(), which applies sixthsSnapArea and
// ignoredSnapAreas as SnapAreaModel.migrate does. The ignored mask is also passed
// through, as the resolver checks it per area. TodoActive and TodoSide are left
// for the caller, which knows the dragged window and the Todo state.
func snapAreaOptionsFor(settings SettingsSnapshot) snapAreaOptions {
	ignored := snapAreaOption(settings.IgnoredSnapAreas)
	migratedLandscape, migratedPortrait := migrateSnapAreas(defaultSnapLandscape(), defaultSnapPortrait(), settings.SixthsSnapArea, ignored)
	landscape, portrait := migratedLandscape, migratedPortrait
	if settings.LandscapeSnapAreas != nil {
		landscape = cloneSnapMap(settings.LandscapeSnapAreas)
	}
	if settings.PortraitSnapAreas != nil {
		portrait = cloneSnapMap(settings.PortraitSnapAreas)
	}
	return snapAreaOptions{
		MarginTop:     settings.SnapEdgeMarginTop,
		MarginBottom:  settings.SnapEdgeMarginBottom,
		MarginLeft:    settings.SnapEdgeMarginLeft,
		MarginRight:   settings.SnapEdgeMarginRight,
		CornerSize:    settings.CornerSnapAreaSize,
		ShortEdgeSize: settings.ShortEdgeSnapAreaSize,
		EarlyDistance: settings.SnapBeforeReachingEdges,
		Ignored:       ignored,
		Landscape:     landscape,
		Portrait:      portrait,
	}
}

// migrateSnapAreas is SnapAreaModel.migrate as a pure function. It starts from
// the given landscape and portrait maps, which are not modified, and returns the
// migrated copies. sixths is Defaults.sixthsSnapArea.userEnabled, and ignored is
// the ignoredSnapAreas bitmask.
func migrateSnapAreas(landscape, portrait map[directional]snapAreaConfig, sixths bool, ignored snapAreaOption) (map[directional]snapAreaConfig, map[directional]snapAreaConfig) {
	land := cloneSnapMap(landscape)
	port := cloneSnapMap(portrait)

	if sixths {
		land[dirTop] = snapAreaConfig{compound: compoundTopSixths}
		land[dirBottom] = snapAreaConfig{compound: compoundBottomSixths}
	}

	if ignored <= 0 {
		return land, port
	}

	optionFor := []struct {
		d   directional
		opt snapAreaOption
	}{
		{dirTopLeft, snapOptTopLeft},
		{dirTop, snapOptTop},
		{dirTopRight, snapOptTopRight},
		{dirLeft, snapOptLeft},
		{dirRight, snapOptRight},
		{dirBottomLeft, snapOptBottomLeft},
		{dirBottom, snapOptBottom},
		{dirBottomRight, snapOptBottomRight},
	}
	for _, o := range optionFor {
		if ignored.contains(o.opt) {
			delete(land, o.d)
			delete(port, o.d)
		}
	}

	if ignored.contains(snapOptBottomLeftShort) && ignored.contains(snapOptTopLeftShort) {
		land[dirLeft] = snapAreaConfig{action: actLeftHalf}
	}
	if ignored.contains(snapOptBottomRightShort) && ignored.contains(snapOptTopRightShort) {
		land[dirRight] = snapAreaConfig{action: actRightHalf}
	}
	return land, port
}

func cloneSnapMap(m map[directional]snapAreaConfig) map[directional]snapAreaConfig {
	out := make(map[directional]snapAreaConfig, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
