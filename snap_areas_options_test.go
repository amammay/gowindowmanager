package main

import (
	"reflect"
	"testing"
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
			if !reflect.DeepEqual(gotLand, tt.wantLand) {
				t.Errorf("landscape = %v\nwant %v", gotLand, tt.wantLand)
			}
			if !reflect.DeepEqual(gotPort, tt.wantPort) {
				t.Errorf("portrait = %v\nwant %v", gotPort, tt.wantPort)
			}
			if !reflect.DeepEqual(defLand, landBefore) || !reflect.DeepEqual(defPort, portBefore) {
				t.Errorf("migrate modified its inputs")
			}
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
	if !reflect.DeepEqual(got, want) {
		t.Errorf("option bits = %v, want %v", got, want)
	}
	if snapOptAll() != 4095 {
		t.Errorf("all = %d, want 4095", snapOptAll())
	}
	if !snapOptAll().contains(snapOptBottomRightShort) || snapOptTop.contains(snapOptBottom) {
		t.Errorf("contains misbehaves")
	}
}

func TestDefaultSnapAreaOptions(t *testing.T) {
	o := defaultSnapAreaOptions()
	if o.MarginTop != 5 || o.MarginBottom != 5 || o.MarginLeft != 5 || o.MarginRight != 5 {
		t.Errorf("margins = %+v", o)
	}
	if o.CornerSize != 20 || o.ShortEdgeSize != 145 || o.EarlyDistance != 0 || o.Ignored != 0 {
		t.Errorf("sizes = %+v", o)
	}
	if o.TodoActive || o.TodoSide != todoSideRight {
		t.Errorf("todo = %v side %v", o.TodoActive, o.TodoSide)
	}
	if !reflect.DeepEqual(o.Landscape, defaultSnapLandscape()) || !reflect.DeepEqual(o.Portrait, defaultSnapPortrait()) {
		t.Errorf("default maps differ")
	}
	// Each call returns fresh maps, so changing one set of options leaves the next unchanged.
	o.Landscape[dirTop] = snapAreaConfig{action: actTopHalf}
	if defaultSnapAreaOptions().Landscape[dirTop].action != actMaximize {
		t.Errorf("defaults share a map between calls")
	}
}

func TestSnapAreaOptionsForDefaults(t *testing.T) {
	got := snapAreaOptionsFor(DefaultSettings())
	want := defaultSnapAreaOptions()
	if got.MarginTop != want.MarginTop || got.MarginBottom != want.MarginBottom ||
		got.MarginLeft != want.MarginLeft || got.MarginRight != want.MarginRight ||
		got.CornerSize != want.CornerSize || got.ShortEdgeSize != want.ShortEdgeSize ||
		got.EarlyDistance != want.EarlyDistance || got.Ignored != want.Ignored {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(got.Landscape, want.Landscape) || !reflect.DeepEqual(got.Portrait, want.Portrait) {
		t.Fatalf("default maps differ: landscape %+v portrait %+v", got.Landscape, got.Portrait)
	}
	if got.TodoActive || got.TodoSide != 0 {
		t.Fatalf("Todo fields belong to the caller and must stay unset: active=%v side=%d", got.TodoActive, got.TodoSide)
	}
}

func TestSnapAreaOptionsForSettings(t *testing.T) {
	s := DefaultSettings()
	s.SnapEdgeMarginTop, s.SnapEdgeMarginBottom, s.SnapEdgeMarginLeft, s.SnapEdgeMarginRight = 1, 2, 3, 4
	s.CornerSnapAreaSize = 30
	s.ShortEdgeSnapAreaSize = 99
	s.SnapBeforeReachingEdges = 7.5
	got := snapAreaOptionsFor(s)
	if got.MarginTop != 1 || got.MarginBottom != 2 || got.MarginLeft != 3 || got.MarginRight != 4 {
		t.Errorf("margins = %v %v %v %v", got.MarginTop, got.MarginBottom, got.MarginLeft, got.MarginRight)
	}
	if got.CornerSize != 30 || got.ShortEdgeSize != 99 || got.EarlyDistance != 7.5 {
		t.Errorf("sizes = corner %v short %v early %v", got.CornerSize, got.ShortEdgeSize, got.EarlyDistance)
	}
}

func TestSnapAreaOptionsForSixthsAndIgnored(t *testing.T) {
	defLand, defPort := defaultSnapLandscape(), defaultSnapPortrait()

	sixths := DefaultSettings()
	sixths.SixthsSnapArea = true
	got := snapAreaOptionsFor(sixths)
	if got.Landscape[dirTop].compound != compoundTopSixths || got.Landscape[dirBottom].compound != compoundBottomSixths {
		t.Errorf("sixths did not replace the landscape top and bottom: %+v", got.Landscape)
	}
	if !reflect.DeepEqual(got.Portrait, defPort) {
		t.Errorf("sixths must not change the portrait map: %+v", got.Portrait)
	}

	ignored := DefaultSettings()
	ignored.IgnoredSnapAreas = int(snapOptTop)
	got = snapAreaOptionsFor(ignored)
	if got.Ignored != snapOptTop {
		t.Errorf("Ignored = %b, want top only", got.Ignored)
	}
	if _, ok := got.Landscape[dirTop]; ok {
		t.Error("ignored top must remove the landscape top area")
	}
	if _, ok := got.Portrait[dirTop]; ok {
		t.Error("ignored top must remove the portrait top area")
	}
	if got.Landscape[dirLeft].compound != defLand[dirLeft].compound {
		t.Error("an unrelated area must keep its default")
	}

	// The short-edge pair replaces the left and right compounds with halves, as migrate does.
	pair := DefaultSettings()
	pair.IgnoredSnapAreas = int(snapOptTopLeftShort | snapOptBottomLeftShort)
	got = snapAreaOptionsFor(pair)
	if got.Landscape[dirLeft].action != actLeftHalf {
		t.Errorf("short-edge pair left = %+v, want left-half", got.Landscape[dirLeft])
	}

	// The resolver reads the migrated maps: with top ignored, the top middle no longer snaps.
	frame := snapFrame{0, 0, 1000, 800}
	if area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(DefaultSettings())); area == nil || area.Action != actMaximize {
		t.Fatalf("default top middle = %+v, want maximize", area)
	}
	if area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(ignored)); area != nil {
		t.Fatalf("ignored top middle = %+v, want nil", area)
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
	if !reflect.DeepEqual(got.Landscape, map[directional]snapAreaConfig{
		dirTop:  {action: actMaximize},
		dirLeft: {compound: compoundLeftTopBottomHalf},
	}) {
		t.Fatalf("configured landscape was migrated: %+v", got.Landscape)
	}
	// The portrait map is unconfigured, so the ignored top still removes its area.
	if _, ok := got.Portrait[dirTop]; ok {
		t.Fatal("unconfigured portrait must still migrate the ignored top")
	}
	if got.Portrait[dirLeft].compound != compoundPortraitThirdsSide {
		t.Fatalf("unconfigured portrait left changed: %+v", got.Portrait[dirLeft])
	}
	if got.Ignored != snapOptTop {
		t.Fatalf("Ignored = %b", got.Ignored)
	}
}

func TestSnapAreaOptionsForConfiguredEmptyMapsSnapNothing(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{}
	got := snapAreaOptionsFor(s)
	if got.Landscape == nil || len(got.Landscape) != 0 {
		t.Fatalf("configured empty landscape = %+v; want an empty, non-nil map", got.Landscape)
	}
	if !reflect.DeepEqual(got.Portrait, defaultSnapPortrait()) {
		t.Fatalf("unconfigured portrait must keep the default: %+v", got.Portrait)
	}
	// Mutating the returned map must not reach the settings.
	got.Landscape[dirTop] = snapAreaConfig{action: actMaximize}
	if len(s.LandscapeSnapAreas) != 0 {
		t.Fatal("snapAreaOptionsFor must copy the configured map")
	}
}

// A configured {} edge does not snap: the cursor at that edge finds no area on
// this screen, while the default map does find one there.
func TestSnapAreaConfiguredEmptyEdgeDoesNotSnap(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	bottomMiddle := snapPoint{500, 2}

	def := DefaultSettings()
	if area := snapAreaContainingCursor([]snapFrame{frame}, bottomMiddle, nil, snapAreaOptionsFor(def)); area == nil {
		t.Fatal("default bottom middle must snap (thirds)")
	}

	s := DefaultSettings()
	landscape := defaultSnapLandscape()
	landscape[dirBottom] = snapAreaConfig{}
	s.LandscapeSnapAreas = landscape
	if area := snapAreaContainingCursor([]snapFrame{frame}, bottomMiddle, nil, snapAreaOptionsFor(s)); area != nil {
		t.Fatalf("configured {} bottom snapped to %+v", area)
	}
	// The other edges of the same configured map still snap.
	if area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(s)); area == nil || area.Action != actMaximize {
		t.Fatalf("configured top middle = %+v, want maximize", area)
	}
}
