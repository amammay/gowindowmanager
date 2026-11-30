package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapAreaOptionsForDefaults(t *testing.T) {
	got := snapAreaOptionsFor(DefaultSettings())
	want := snaparea.DefaultOptions()
	require.Falsef(t, got.MarginTop != want.MarginTop || got.MarginBottom != want.MarginBottom ||
		got.MarginLeft != want.MarginLeft || got.MarginRight != want.MarginRight ||
		got.CornerSize != want.CornerSize || got.ShortEdgeSize != want.ShortEdgeSize ||
		got.EarlyDistance != want.EarlyDistance || got.Ignored != want.Ignored, "defaults = %+v, want %+v", got, want)
	require.Falsef(t, !reflect.DeepEqual(got.Landscape, want.Landscape) || !reflect.DeepEqual(got.Portrait, want.Portrait), "default maps differ: landscape %+v portrait %+v", got.Landscape, got.Portrait)
	require.Falsef(t, got.TodoActive || got.TodoSide != 0, "Todo fields belong to the caller and must stay unset: active=%v side=%d", got.TodoActive, got.TodoSide)
}

func TestSnapAreaOptionsForSettings(t *testing.T) {
	s := DefaultSettings()
	s.SnapEdgeMarginTop, s.SnapEdgeMarginBottom, s.SnapEdgeMarginLeft, s.SnapEdgeMarginRight = 1, 2, 3, 4
	s.CornerSnapAreaSize = 30
	s.ShortEdgeSnapAreaSize = 99
	s.SnapBeforeReachingEdges = 7.5
	got := snapAreaOptionsFor(s)
	assert.Falsef(t, got.MarginTop != 1 || got.MarginBottom != 2 || got.MarginLeft != 3 || got.MarginRight != 4, "margins = %v %v %v %v", got.MarginTop, got.MarginBottom, got.MarginLeft, got.MarginRight)
	assert.Falsef(t, got.CornerSize != 30 || got.ShortEdgeSize != 99 || got.EarlyDistance != 7.5, "sizes = corner %v short %v early %v", got.CornerSize, got.ShortEdgeSize, got.EarlyDistance)
}

func TestSnapAreaOptionsForSixthsAndIgnored(t *testing.T) {
	defLand, defPort := snaparea.DefaultLandscape(), snaparea.DefaultPortrait()

	sixths := DefaultSettings()
	sixths.SixthsSnapArea = true
	got := snapAreaOptionsFor(sixths)
	assert.Falsef(t, got.Landscape[snaparea.DirTop].Compound != snaparea.CompoundTopSixths || got.Landscape[snaparea.DirBottom].Compound != snaparea.CompoundBottomSixths, "sixths did not replace the landscape top and bottom: %+v", got.Landscape)
	assert.Equalf(t, defPort, got.Portrait, "sixths must not change the portrait map: %+v", got.Portrait)

	ignored := DefaultSettings()
	ignored.IgnoredSnapAreas = int(snaparea.OptTop)
	got = snapAreaOptionsFor(ignored)
	assert.Equalf(t, snaparea.Option(snaparea.OptTop), got.Ignored, "Ignored = %b, want top only", got.Ignored)
	{
		_, ok := got.Landscape[snaparea.DirTop]
		assert.False(t, ok, "ignored top must remove the landscape top area")
	}
	{
		_, ok := got.Portrait[snaparea.DirTop]
		assert.False(t, ok, "ignored top must remove the portrait top area")
	}
	assert.Equal(t, defLand[snaparea.DirLeft].Compound, got.Landscape[snaparea.DirLeft].Compound, "an unrelated area must keep its default")

	// The short-edge pair replaces the left and right compounds with halves, as migrate does.
	pair := DefaultSettings()
	pair.IgnoredSnapAreas = int(snaparea.OptTopLeftShort | snaparea.OptBottomLeftShort)
	got = snapAreaOptionsFor(pair)
	if got.Landscape[snaparea.DirLeft].Action != snaparea.ActLeftHalf {
		assert.Failf(t, "test failure", "short-edge pair left = %+v, want left-half", got.Landscape[snaparea.DirLeft])
	}

	// The resolver reads the migrated maps: with top ignored, the top middle no longer snaps.
	frame := snaparea.Frame{X: 0, Y: 0, W: 1000, H: 800}
	{
		area := snaparea.ResolveAt([]snaparea.Frame{frame}, snaparea.Point{X: 500, Y: 798}, nil, snapAreaOptionsFor(DefaultSettings()))
		require.Falsef(t, area == nil || area.Action != snaparea.ActMaximize, "default top middle = %+v, want maximize", area)
	}
	{
		area := snaparea.ResolveAt([]snaparea.Frame{frame}, snaparea.Point{X: 500, Y: 798}, nil, snapAreaOptionsFor(ignored))
		require.Nilf(t, area, "ignored top middle = %+v, want nil", area)
	}
}

// A configured map is used as it is: migrate() does not run for it, so sixths
// and ignored areas do not change it. An unconfigured map still migrates.
func TestSnapAreaOptionsForConfiguredMapsSkipMigration(t *testing.T) {
	s := DefaultSettings()
	s.SixthsSnapArea = true
	s.IgnoredSnapAreas = int(snaparea.OptTop)
	s.LandscapeSnapAreas = map[snaparea.Directional]snaparea.Config{
		snaparea.DirTop:  {Action: snaparea.ActMaximize},
		snaparea.DirLeft: {Compound: snaparea.CompoundLeftTopBottomHalf},
	}
	got := snapAreaOptionsFor(s)
	require.Equalf(t, map[snaparea.Directional]snaparea.Config{
		snaparea.DirTop:  {Action: snaparea.ActMaximize},
		snaparea.DirLeft: {Compound: snaparea.CompoundLeftTopBottomHalf},
	}, got.Landscape, "configured landscape was migrated: %+v", got.Landscape)
	// The portrait map is unconfigured, so the ignored top still removes its area.
	{
		_, ok := got.Portrait[snaparea.DirTop]
		require.False(t, ok, "unconfigured portrait must still migrate the ignored top")
	}
	if got.Portrait[snaparea.DirLeft].Compound != snaparea.CompoundPortraitThirdsSide {
		require.FailNowf(t, "test failure", "unconfigured portrait left changed: %+v", got.Portrait[snaparea.DirLeft])
	}
	require.Equalf(t, snaparea.Option(snaparea.OptTop), got.Ignored, "Ignored = %b", got.Ignored)
}

func TestSnapAreaOptionsForConfiguredEmptyMapsSnapNothing(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[snaparea.Directional]snaparea.Config{}
	got := snapAreaOptionsFor(s)
	require.Falsef(t, got.Landscape == nil || len(got.Landscape) != 0, "configured empty landscape = %+v; want an empty, non-nil map", got.Landscape)
	require.Equalf(t, snaparea.DefaultPortrait(), got.Portrait, "unconfigured portrait must keep the default: %+v", got.Portrait)
	// Mutating the returned map must not reach the settings.
	got.Landscape[snaparea.DirTop] = snaparea.Config{Action: snaparea.ActMaximize}
	require.Len(t, s.LandscapeSnapAreas, 0, "snapAreaOptionsFor must copy the configured map")
}

// A configured {} edge does not snap: the cursor at that edge finds no area on
// this screen, while the default map does find one there.
func TestSnapAreaConfiguredEmptyEdgeDoesNotSnap(t *testing.T) {
	frame := snaparea.Frame{X: 0, Y: 0, W: 1000, H: 800}
	bottomMiddle := snaparea.Point{X: 500, Y: 2}

	def := DefaultSettings()
	{
		area := snaparea.ResolveAt([]snaparea.Frame{frame}, bottomMiddle, nil, snapAreaOptionsFor(def))
		require.NotNil(t, area, "default bottom middle must snap (thirds)")
	}

	s := DefaultSettings()
	landscape := snaparea.DefaultLandscape()
	landscape[snaparea.DirBottom] = snaparea.Config{}
	s.LandscapeSnapAreas = landscape
	{
		area := snaparea.ResolveAt([]snaparea.Frame{frame}, bottomMiddle, nil, snapAreaOptionsFor(s))
		require.Nilf(t, area, "configured {} bottom snapped to %+v", area)
	}
	// The other edges of the same configured map still snap.
	{
		area := snaparea.ResolveAt([]snaparea.Frame{frame}, snaparea.Point{X: 500, Y: 798}, nil, snapAreaOptionsFor(s))
		require.Falsef(t, area == nil || area.Action != snaparea.ActMaximize, "configured top middle = %+v, want maximize", area)
	}
}
