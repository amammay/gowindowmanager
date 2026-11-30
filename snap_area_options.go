package main

import "github.com/amammay/gowindowmanager/internal/snaparea"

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
func snapAreaOptionsFor(settings SettingsSnapshot) snaparea.Options {
	ignored := snaparea.Option(settings.IgnoredSnapAreas)
	migratedLandscape, migratedPortrait := snaparea.Migrate(snaparea.DefaultLandscape(), snaparea.DefaultPortrait(), settings.SixthsSnapArea, ignored)
	landscape, portrait := migratedLandscape, migratedPortrait
	if settings.LandscapeSnapAreas != nil {
		landscape = snaparea.CloneMap(settings.LandscapeSnapAreas)
	}
	if settings.PortraitSnapAreas != nil {
		portrait = snaparea.CloneMap(settings.PortraitSnapAreas)
	}
	return snaparea.Options{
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
