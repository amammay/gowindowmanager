package main

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrateSnapAreas(t *testing.T) {
	defLand := defaultSnapLandscape()
	defPort := defaultSnapPortrait()

	withLand := func(d directional, c snapAreaConfig) map[directional]snapAreaConfig {
		m := defaultSnapLandscape()
		m[d] = c
		return m
	}
	sixthsLand := defaultSnapLandscape()
	sixthsLand[dirTop] = snapAreaConfig{compound: compoundTopSixths}
	sixthsLand[dirBottom] = snapAreaConfig{compound: compoundBottomSixths}

	tests := []struct {
		name     string
		sixths   bool
		ignored  snapAreaOption
		wantLand map[directional]snapAreaConfig
		wantPort map[directional]snapAreaConfig
	}{
		{name: "no migration", wantLand: defLand, wantPort: defPort},
		{name: "sixths sets top and bottom compounds", sixths: true, wantLand: sixthsLand, wantPort: defPort},
		{name: "ignored top removes top on both orientations", ignored: snapOptTop,
			wantLand: withoutKeys(defLand, dirTop), wantPort: withoutKeys(defPort, dirTop)},
		{name: "ignored left removes left on both orientations", ignored: snapOptLeft,
			wantLand: withoutKeys(defLand, dirLeft), wantPort: withoutKeys(defPort, dirLeft)},
		{name: "ignored bottom removes bottom on both orientations", ignored: snapOptBottom,
			wantLand: withoutKeys(defLand, dirBottom), wantPort: withoutKeys(defPort, dirBottom)},
		{name: "one left short edge alone leaves left alone", ignored: snapOptBottomLeftShort,
			wantLand: defLand, wantPort: defPort},
		{name: "both left short edges make landscape left a half", ignored: snapOptBottomLeftShort | snapOptTopLeftShort,
			wantLand: withLand(dirLeft, snapAreaConfig{action: actLeftHalf}), wantPort: defPort},
		{name: "both right short edges make landscape right a half", ignored: snapOptBottomRightShort | snapOptTopRightShort,
			wantLand: withLand(dirRight, snapAreaConfig{action: actRightHalf}), wantPort: defPort},
		{name: "sixths then ignored top removes the migrated top", sixths: true, ignored: snapOptTop,
			wantLand: func() map[directional]snapAreaConfig {
				m := withoutKeys(defLand, dirTop)
				m[dirBottom] = snapAreaConfig{compound: compoundBottomSixths}
				return m
			}(),
			wantPort: withoutKeys(defPort, dirTop)},
		{name: "left and both left short edges ignored", ignored: snapOptLeft | snapOptBottomLeftShort | snapOptTopLeftShort,
			wantLand: withLand(dirLeft, snapAreaConfig{action: actLeftHalf}), wantPort: withoutKeys(defPort, dirLeft)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			landBefore := cloneSnapMap(defLand)
			portBefore := cloneSnapMap(defPort)
			gotLand, gotPort := migrateSnapAreas(defLand, defPort, tt.sixths, tt.ignored)
			assert.Equalf(t, tt.wantLand, gotLand, "landscape = %v\nwant %v", gotLand, tt.wantLand)
			assert.Equalf(t, tt.wantPort, gotPort, "portrait = %v\nwant %v", gotPort, tt.wantPort)
			assert.Falsef(t, !reflect.DeepEqual(defLand, landBefore) || !reflect.DeepEqual(defPort, portBefore), "migrate modified its inputs")
		})
	}
}

// withoutKeys returns a copy of m without the given keys.
func withoutKeys(m map[directional]snapAreaConfig, keys ...directional) map[directional]snapAreaConfig {
	out := cloneSnapMap(m)
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// snapOptAll is every option bit, as upstream's SnapAreaOption.all.
func snapOptAll() snapAreaOption {
	return snapOptTop | snapOptBottom | snapOptLeft | snapOptRight |
		snapOptTopLeft | snapOptTopRight | snapOptBottomLeft | snapOptBottomRight |
		snapOptTopLeftShort | snapOptTopRightShort | snapOptBottomLeftShort | snapOptBottomRightShort
}

func TestSnapAreaOptionBits(t *testing.T) {
	want := []snapAreaOption{1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 1024, 2048}
	got := []snapAreaOption{
		snapOptTop, snapOptBottom, snapOptLeft, snapOptRight,
		snapOptTopLeft, snapOptTopRight, snapOptBottomLeft, snapOptBottomRight,
		snapOptTopLeftShort, snapOptTopRightShort, snapOptBottomLeftShort, snapOptBottomRightShort,
	}
	assert.Equalf(t, want, got, "option bits = %v, want %v", got, want)
	if snapOptAll() != 4095 {
		assert.Failf(t, "test failure", "all = %d, want 4095", snapOptAll())
	}
	assert.Falsef(t, !snapOptAll().contains(snapOptBottomRightShort) || snapOptTop.contains(snapOptBottom), "contains misbehaves")
}

func TestDefaultSnapAreaOptions(t *testing.T) {
	o := defaultSnapAreaOptions()
	assert.Falsef(t, o.MarginTop != 5 || o.MarginBottom != 5 || o.MarginLeft != 5 || o.MarginRight != 5, "margins = %+v", o)
	assert.Falsef(t, o.CornerSize != 20 || o.ShortEdgeSize != 145 || o.EarlyDistance != 0 || o.Ignored != 0, "sizes = %+v", o)
	assert.Falsef(t, o.TodoActive || o.TodoSide != todoSideRight, "todo = %v side %v", o.TodoActive, o.TodoSide)
	assert.Falsef(t, !reflect.DeepEqual(o.Landscape, defaultSnapLandscape()) || !reflect.DeepEqual(o.Portrait, defaultSnapPortrait()), "default maps differ")
	// Each call returns fresh maps, so changing one set of options leaves the next unchanged.
	o.Landscape[dirTop] = snapAreaConfig{action: actTopHalf}
	assert.Truef(t, (defaultSnapAreaOptions().Landscape[dirTop].action) == (actMaximize), "defaults share a map between calls")
}

func TestSnapAreaOptionsForDefaults(t *testing.T) {
	got := snapAreaOptionsFor(DefaultSettings())
	want := defaultSnapAreaOptions()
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
	defLand, defPort := defaultSnapLandscape(), defaultSnapPortrait()

	sixths := DefaultSettings()
	sixths.SixthsSnapArea = true
	got := snapAreaOptionsFor(sixths)
	assert.Falsef(t, got.Landscape[dirTop].compound != compoundTopSixths || got.Landscape[dirBottom].compound != compoundBottomSixths, "sixths did not replace the landscape top and bottom: %+v", got.Landscape)
	assert.Equalf(t, defPort, got.Portrait, "sixths must not change the portrait map: %+v", got.Portrait)

	ignored := DefaultSettings()
	ignored.IgnoredSnapAreas = int(snapOptTop)
	got = snapAreaOptionsFor(ignored)
	assert.Equalf(t, snapAreaOption(snapOptTop), got.Ignored, "Ignored = %b, want top only", got.Ignored)
	{
		_, ok := got.Landscape[dirTop]
		assert.False(t, ok, "ignored top must remove the landscape top area")
	}
	{
		_, ok := got.Portrait[dirTop]
		assert.False(t, ok, "ignored top must remove the portrait top area")
	}
	assert.Equal(t, defLand[dirLeft].compound, got.Landscape[dirLeft].compound, "an unrelated area must keep its default")

	// The short-edge pair replaces the left and right compounds with halves, as migrate does.
	pair := DefaultSettings()
	pair.IgnoredSnapAreas = int(snapOptTopLeftShort | snapOptBottomLeftShort)
	got = snapAreaOptionsFor(pair)
	if got.Landscape[dirLeft].action != actLeftHalf {
		assert.Failf(t, "test failure", "short-edge pair left = %+v, want left-half", got.Landscape[dirLeft])
	}

	// The resolver reads the migrated maps: with top ignored, the top middle no longer snaps.
	frame := snapFrame{0, 0, 1000, 800}
	{
		area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(DefaultSettings()))
		require.Falsef(t, area == nil || area.Action != actMaximize, "default top middle = %+v, want maximize", area)
	}
	{
		area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(ignored))
		require.Nilf(t, area, "ignored top middle = %+v, want nil", area)
	}
}

// A configured map is used as it is: migrate() does not run for it, so sixths
// and ignored areas do not change it. An unconfigured map still migrates.
func TestSnapAreaOptionsForConfiguredMapsSkipMigration(t *testing.T) {
	s := DefaultSettings()
	s.SixthsSnapArea = true
	s.IgnoredSnapAreas = int(snapOptTop)
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{
		dirTop:  {action: actMaximize},
		dirLeft: {compound: compoundLeftTopBottomHalf},
	}
	got := snapAreaOptionsFor(s)
	require.Equalf(t, map[directional]snapAreaConfig{
		dirTop:  {action: actMaximize},
		dirLeft: {compound: compoundLeftTopBottomHalf},
	}, got.Landscape, "configured landscape was migrated: %+v", got.Landscape)
	// The portrait map is unconfigured, so the ignored top still removes its area.
	{
		_, ok := got.Portrait[dirTop]
		require.False(t, ok, "unconfigured portrait must still migrate the ignored top")
	}
	if got.Portrait[dirLeft].compound != compoundPortraitThirdsSide {
		require.FailNowf(t, "test failure", "unconfigured portrait left changed: %+v", got.Portrait[dirLeft])
	}
	require.Equalf(t, snapAreaOption(snapOptTop), got.Ignored, "Ignored = %b", got.Ignored)
}

func TestSnapAreaOptionsForConfiguredEmptyMapsSnapNothing(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{}
	got := snapAreaOptionsFor(s)
	require.Falsef(t, got.Landscape == nil || len(got.Landscape) != 0, "configured empty landscape = %+v; want an empty, non-nil map", got.Landscape)
	require.Equalf(t, defaultSnapPortrait(), got.Portrait, "unconfigured portrait must keep the default: %+v", got.Portrait)
	// Mutating the returned map must not reach the settings.
	got.Landscape[dirTop] = snapAreaConfig{action: actMaximize}
	require.Len(t, s.LandscapeSnapAreas, 0, "snapAreaOptionsFor must copy the configured map")
}

// A configured {} edge does not snap: the cursor at that edge finds no area on
// this screen, while the default map does find one there.
func TestSnapAreaConfiguredEmptyEdgeDoesNotSnap(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	bottomMiddle := snapPoint{500, 2}

	def := DefaultSettings()
	{
		area := snapAreaContainingCursor([]snapFrame{frame}, bottomMiddle, nil, snapAreaOptionsFor(def))
		require.NotNil(t, area, "default bottom middle must snap (thirds)")
	}

	s := DefaultSettings()
	landscape := defaultSnapLandscape()
	landscape[dirBottom] = snapAreaConfig{}
	s.LandscapeSnapAreas = landscape
	{
		area := snapAreaContainingCursor([]snapFrame{frame}, bottomMiddle, nil, snapAreaOptionsFor(s))
		require.Nilf(t, area, "configured {} bottom snapped to %+v", area)
	}
	// The other edges of the same configured map still snap.
	{
		area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(s))
		require.Falsef(t, area == nil || area.Action != actMaximize, "configured top middle = %+v, want maximize", area)
	}
}
