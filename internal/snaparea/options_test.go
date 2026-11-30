package snaparea

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMigrateSnapAreas(t *testing.T) {
	defLand := DefaultLandscape()
	defPort := DefaultPortrait()

	withLand := func(d Directional, c Config) map[Directional]Config {
		m := DefaultLandscape()
		m[d] = c
		return m
	}
	sixthsLand := DefaultLandscape()
	sixthsLand[DirTop] = Config{Compound: CompoundTopSixths}
	sixthsLand[DirBottom] = Config{Compound: CompoundBottomSixths}

	tests := []struct {
		name     string
		sixths   bool
		ignored  Option
		wantLand map[Directional]Config
		wantPort map[Directional]Config
	}{
		{name: "no migration", wantLand: defLand, wantPort: defPort},
		{name: "sixths sets top and bottom compounds", sixths: true, wantLand: sixthsLand, wantPort: defPort},
		{name: "ignored top removes top on both orientations", ignored: OptTop,
			wantLand: withoutKeys(defLand, DirTop), wantPort: withoutKeys(defPort, DirTop)},
		{name: "ignored left removes left on both orientations", ignored: OptLeft,
			wantLand: withoutKeys(defLand, DirLeft), wantPort: withoutKeys(defPort, DirLeft)},
		{name: "ignored bottom removes bottom on both orientations", ignored: OptBottom,
			wantLand: withoutKeys(defLand, DirBottom), wantPort: withoutKeys(defPort, DirBottom)},
		{name: "one left short edge alone leaves left alone", ignored: OptBottomLeftShort,
			wantLand: defLand, wantPort: defPort},
		{name: "both left short edges make landscape left a half", ignored: OptBottomLeftShort | OptTopLeftShort,
			wantLand: withLand(DirLeft, Config{Action: ActLeftHalf}), wantPort: defPort},
		{name: "both right short edges make landscape right a half", ignored: OptBottomRightShort | OptTopRightShort,
			wantLand: withLand(DirRight, Config{Action: ActRightHalf}), wantPort: defPort},
		{name: "sixths then ignored top removes the migrated top", sixths: true, ignored: OptTop,
			wantLand: func() map[Directional]Config {
				m := withoutKeys(defLand, DirTop)
				m[DirBottom] = Config{Compound: CompoundBottomSixths}
				return m
			}(),
			wantPort: withoutKeys(defPort, DirTop)},
		{name: "left and both left short edges ignored", ignored: OptLeft | OptBottomLeftShort | OptTopLeftShort,
			wantLand: withLand(DirLeft, Config{Action: ActLeftHalf}), wantPort: withoutKeys(defPort, DirLeft)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			landBefore := CloneMap(defLand)
			portBefore := CloneMap(defPort)
			gotLand, gotPort := Migrate(defLand, defPort, tt.sixths, tt.ignored)
			assert.Equalf(t, tt.wantLand, gotLand, "landscape = %v\nwant %v", gotLand, tt.wantLand)
			assert.Equalf(t, tt.wantPort, gotPort, "portrait = %v\nwant %v", gotPort, tt.wantPort)
			assert.Falsef(t, !reflect.DeepEqual(defLand, landBefore) || !reflect.DeepEqual(defPort, portBefore), "migrate modified its inputs")
		})
	}
}

// withoutKeys returns a copy of m without the given keys.
func withoutKeys(m map[Directional]Config, keys ...Directional) map[Directional]Config {
	out := CloneMap(m)
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// OptAll is every option bit, as upstream's SnapAreaOption.all.
func OptAll() Option {
	return OptTop | OptBottom | OptLeft | OptRight |
		OptTopLeft | OptTopRight | OptBottomLeft | OptBottomRight |
		OptTopLeftShort | OptTopRightShort | OptBottomLeftShort | OptBottomRightShort
}

func TestSnapAreaOptionBits(t *testing.T) {
	want := []Option{1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 1024, 2048}
	got := []Option{
		OptTop, OptBottom, OptLeft, OptRight,
		OptTopLeft, OptTopRight, OptBottomLeft, OptBottomRight,
		OptTopLeftShort, OptTopRightShort, OptBottomLeftShort, OptBottomRightShort,
	}
	assert.Equalf(t, want, got, "option bits = %v, want %v", got, want)
	if OptAll() != 4095 {
		assert.Failf(t, "test failure", "all = %d, want 4095", OptAll())
	}
	assert.Falsef(t, !OptAll().contains(OptBottomRightShort) || OptTop.contains(OptBottom), "contains misbehaves")
}

func TestDefaultSnapAreaOptions(t *testing.T) {
	o := DefaultOptions()
	assert.Falsef(t, o.MarginTop != 5 || o.MarginBottom != 5 || o.MarginLeft != 5 || o.MarginRight != 5, "margins = %+v", o)
	assert.Falsef(t, o.CornerSize != 20 || o.ShortEdgeSize != 145 || o.EarlyDistance != 0 || o.Ignored != 0, "sizes = %+v", o)
	assert.Falsef(t, o.TodoActive || o.TodoSide != TodoSideRight, "todo = %v side %v", o.TodoActive, o.TodoSide)
	assert.Falsef(t, !reflect.DeepEqual(o.Landscape, DefaultLandscape()) || !reflect.DeepEqual(o.Portrait, DefaultPortrait()), "default maps differ")
	// Each call returns fresh maps, so changing one set of options leaves the next unchanged.
	o.Landscape[DirTop] = Config{Action: ActTopHalf}
	assert.Truef(t, (DefaultOptions().Landscape[DirTop].Action) == (ActMaximize), "defaults share a map between calls")
}
