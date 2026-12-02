package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFootprintAnimationFrame(t *testing.T) {
	from := Rect{X: -100, Y: 200, Width: 10, Height: 150}
	target := Rect{X: 0, Y: 100, Width: 110, Height: 50}

	{
		got := footprintAnimationFrame(from, target, -0.1)
		assert.Equalf(t, from, got, "frame before start = %+v, want %+v", got, from)
	}
	{
		got := footprintAnimationFrame(from, target, 1.1)
		assert.Equalf(t, target, got, "frame after finish = %+v, want %+v", got, target)
	}
	got := footprintAnimationFrame(from, target, 0.5)
	want := Rect{X: -3.37635661, Y: 103.37635661, Width: 106.62364339, Height: 53.37635661}
	const tolerance = 1e-6
	assert.Falsef(t, math.Abs(got.X-want.X) > tolerance || math.Abs(got.Y-want.Y) > tolerance ||
		math.Abs(got.Width-want.Width) > tolerance || math.Abs(got.Height-want.Height) > tolerance, "frame halfway through duration = %+v, want %+v", got, want)
	{
		retargeted := footprintAnimationFrame(got, from, 0)
		assert.Equalf(t, got, retargeted, "retarget starts at %+v, want current frame %+v", retargeted, got)
	}
}

func TestFootprintAnimationStart(t *testing.T) {
	target := Rect{X: -600, Y: -300, Width: 600, Height: 400}
	for _, tc := range []struct {
		name      string
		direction snaparea.Directional
		want      Rect
	}{
		{"top left", snaparea.DirTopLeft, Rect{-600, -300, 1, 1}},
		{"top", snaparea.DirTop, Rect{-300, -300, 1, 1}},
		{"top right", snaparea.DirTopRight, Rect{-1, -300, 1, 1}},
		{"left", snaparea.DirLeft, Rect{-600, -100, 1, 1}},
		{"right", snaparea.DirRight, Rect{-1, -100, 1, 1}},
		{"bottom left", snaparea.DirBottomLeft, Rect{-600, 99, 1, 1}},
		{"bottom", snaparea.DirBottom, Rect{-300, 99, 1, 1}},
		{"bottom right", snaparea.DirBottomRight, Rect{-1, 99, 1, 1}},
		{"center", snaparea.DirCenter, Rect{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := footprintAnimationStart(target, tc.direction)
			assert.Equalf(t, tc.want, got, "direction %v: initial frame = %+v, want %+v", tc.direction, got, tc.want)
		})
	}
	tiny := Rect{X: 10, Y: 20, Width: 0.5, Height: 0.5}
	{
		got := footprintAnimationStart(tiny, snaparea.DirBottomRight)
		assert.Equalf(t, tiny, got, "initial frame for a sub-point target = %+v, want %+v", got, tiny)
	}
}

// TestFootprintPresentationTable covers blur, reduce transparency, fade and
// reduce motion together, as upstream's FootprintPresentation decides them.
func TestFootprintPresentationTable(t *testing.T) {
	for _, blur := range []bool{false, true} {
		for _, reduceTransparency := range []bool{false, true} {
			for _, fade := range []bool{false, true} {
				for _, reduceMotion := range []bool{false, true} {
					s := DefaultSettings()
					s.FootprintBlur = blur
					s.FootprintFade = fade
					a := footprintAccessibility{ReduceMotion: reduceMotion, ReduceTransparency: reduceTransparency}
					p := footprintPresentationFor(s, a)

					wantBlur := blur && !reduceTransparency
					assert.Equalf(t, wantBlur, p.UsesBlur, "blur %v reduceTransparency %v: UsesBlur = %v, want %v", blur, reduceTransparency, p.UsesBlur, wantBlur)
					wantAlpha := 0.3
					if wantBlur {
						wantAlpha = 1
					}
					assert.Equalf(t, wantAlpha, p.Alpha, "blur %v reduceTransparency %v: Alpha = %v, want %v", blur, reduceTransparency, p.Alpha, wantAlpha)
					wantFades := fade && !reduceMotion && !reduceTransparency
					assert.Equalf(t, wantFades, p.Fades, "fade %v reduceMotion %v reduceTransparency %v: Fades = %v, want %v", fade, reduceMotion, reduceTransparency, p.Fades, wantFades)
					wantIn, wantOut := 0.0, 0.0
					if wantFades {
						wantIn, wantOut = 0.12, 0.09
					}
					assert.Falsef(t, p.FadeInSeconds != wantIn || p.FadeOutSeconds != wantOut, "fades in %v out %v, want %v and %v", p.FadeInSeconds, p.FadeOutSeconds, wantIn, wantOut)
				}
			}
		}
	}
}

// TestEffectiveFootprintAlpha covers the unset and set alpha with and without blur.
func TestEffectiveFootprintAlpha(t *testing.T) {
	cases := []struct {
		name  string
		alpha *float64
		blur  bool
		want  float64
	}{
		{"unset without blur is 0.3", nil, false, 0.3},
		{"unset with blur is 0", nil, true, 0},
		{"set without blur", footprintFloat(0.6), false, 0.6},
		{"set with blur", footprintFloat(0.6), true, 0.6},
		{"set zero with blur", footprintFloat(0), true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := DefaultSettings()
			s.FootprintAlpha = c.alpha
			{
				got := effectiveFootprintAlpha(s, c.blur)
				assert.Equalf(t, c.want, got, "%s: effectiveFootprintAlpha = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

// TestFootprintPresentationAlphaIsTintWithBlur checks that with blur the window
// stays opaque and the configured alpha is the fill's tint, and that without blur
// the alpha is the window's and the fill is opaque.
func TestFootprintPresentationAlphaIsTintWithBlur(t *testing.T) {
	s := DefaultSettings()
	s.FootprintBlur = true
	s.FootprintAlpha = footprintFloat(0.4)
	p := footprintPresentationFor(s, footprintAccessibility{})
	if p.Alpha != 1 || p.Fill[footprintLight].Alpha != 0.4 || p.Fill[footprintDark].Alpha != 0.4 {
		require.FailNowf(t, "test failure", "blur presentation alpha %v tint %v/%v, want window 1 and tint 0.4", p.Alpha, p.Fill[footprintLight].Alpha, p.Fill[footprintDark].Alpha)
	}

	s.FootprintBlur = false
	p = footprintPresentationFor(s, footprintAccessibility{})
	if p.Alpha != 0.4 || p.Fill[footprintLight].Alpha != 1 {
		require.FailNowf(t, "test failure", "non-blur presentation alpha %v tint %v, want window 0.4 and opaque fill", p.Alpha, p.Fill[footprintLight].Alpha)
	}
}

// TestFootprintPresentationAlphaIsClamped checks the non-blur clamp, which
// upstream applies to the effective value.
func TestFootprintPresentationAlphaIsClamped(t *testing.T) {
	{
		got := footprintClamp(1.5)
		require.Equalf(t, float64(1), got, "footprintClamp(1.5) = %v, want 1", got)
	}
	{
		got := footprintClamp(-0.2)
		require.Equalf(t, float64(0), got, "footprintClamp(-0.2) = %v, want 0", got)
	}
}

// TestEffectiveFootprintBorderWidth covers the unset and set border width in both
// paths, and that a negative value is clamped to zero, as upstream's max(0, value).
func TestEffectiveFootprintBorderWidth(t *testing.T) {
	cases := []struct {
		name   string
		border *float64
		blur   bool
		want   float64
	}{
		{"unset without blur is 2", nil, false, 2},
		{"unset with blur is 1", nil, true, 1},
		{"set without blur", footprintFloat(5), false, 5},
		{"set with blur", footprintFloat(5), true, 5},
		{"set zero with blur", footprintFloat(0), true, 0},
		{"negative clamps to zero", footprintFloat(-3), false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := DefaultSettings()
			s.FootprintBorderWidth = c.border
			{
				got := effectiveFootprintBorderWidth(s, c.blur)
				assert.Equalf(t, c.want, got, "%s: effectiveFootprintBorderWidth = %v, want %v", c.name, got, c.want)
			}
			{
				got := footprintPresentationFor(withBlur(s, c.blur), footprintAccessibility{}).BorderWidth
				assert.Equalf(t, c.want, got, "%s: presentation border = %v, want %v", c.name, got, c.want)
			}
		})
	}
}

func withBlur(s SettingsSnapshot, blur bool) SettingsSnapshot {
	s.FootprintBlur = blur
	return s
}

// TestFootprintFillByAppearance checks the default fill, which is white in light
// mode and black in dark mode with blur and black otherwise, and that a set color
// is the same in both appearances.
func TestFootprintFillByAppearance(t *testing.T) {
	white := footprintRGBA{Red: 1, Green: 1, Blue: 1, Alpha: 0.3}
	black := footprintRGBA{Alpha: 0.3}
	s := DefaultSettings()
	s.FootprintBlur = true
	s.FootprintAlpha = footprintFloat(0.3)
	p := footprintPresentationFor(s, footprintAccessibility{})
	if p.Fill[footprintLight] != white || p.Fill[footprintDark] != black {
		require.FailNowf(t, "test failure", "blur unset fill light %+v dark %+v, want white and black at tint 0.3", p.Fill[footprintLight], p.Fill[footprintDark])
	}

	s.FootprintBlur = false
	s.FootprintAlpha = nil
	p = footprintPresentationFor(s, footprintAccessibility{})
	opaqueBlack := footprintRGBA{Alpha: 1}
	if p.Fill[footprintLight] != opaqueBlack || p.Fill[footprintDark] != opaqueBlack {
		require.FailNowf(t, "test failure", "without blur the unset fill is black in both appearances, got %+v and %+v", p.Fill[footprintLight], p.Fill[footprintDark])
	}

	s.FootprintBlur = true
	s.FootprintAlpha = footprintFloat(0.5)
	s.FootprintColor = &footprintColor{Red: 0.2, Green: 0.4, Blue: 0.6, Alpha: 0.1}
	p = footprintPresentationFor(s, footprintAccessibility{})
	want := footprintRGBA{Red: 0.2, Green: 0.4, Blue: 0.6, Alpha: 0.5}
	if p.Fill[footprintLight] != want || p.Fill[footprintDark] != want {
		require.FailNowf(t, "test failure", "set color fill light %+v dark %+v, want %+v in both", p.Fill[footprintLight], p.Fill[footprintDark], want)
	}
}

// TestFootprintBordersAndShadow checks the stroke and shadow of each path and
// appearance.
func TestFootprintBordersAndShadow(t *testing.T) {
	s := DefaultSettings()
	s.FootprintBlur = true
	p := footprintPresentationFor(s, footprintAccessibility{})
	if p.Border[footprintLight] != (footprintRGBA{Red: 0.35, Green: 0.35, Blue: 0.35, Alpha: 0.35}) ||
		p.Border[footprintDark] != (footprintRGBA{Red: 0.7, Green: 0.7, Blue: 0.7, Alpha: 0.35}) {
		require.FailNowf(t, "test failure", "blur borders %+v and %+v", p.Border[footprintLight], p.Border[footprintDark])
	}
	require.Equalf(t, [2]float64{0.42, 0.65}, p.ShadowOpacity, "shadow opacity %v, want light 0.42 and dark 0.65", p.ShadowOpacity)

	s.FootprintBlur = false
	p = footprintPresentationFor(s, footprintAccessibility{})
	gray := footprintRGBA{Red: footprintLightGray, Green: footprintLightGray, Blue: footprintLightGray, Alpha: 1}
	if p.Border[footprintLight] != gray || p.Border[footprintDark] != gray {
		require.FailNowf(t, "test failure", "non-blur border %+v and %+v, want light gray in both", p.Border[footprintLight], p.Border[footprintDark])
	}
}

// TestFootprintBlurAppearance checks that the blur appearance applies only with
// blur, and that reduce transparency turns the blur off, so no appearance applies.
func TestFootprintBlurAppearance(t *testing.T) {
	for _, mode := range []int{blurAppearanceSystem, blurAppearanceLight, blurAppearanceDark} {
		s := DefaultSettings()
		s.FootprintBlur = true
		s.BlurAppearance = mode
		{
			got := footprintPresentationFor(s, footprintAccessibility{}).BlurAppearance
			assert.Equalf(t, mode, got, "blur with appearance %d: BlurAppearance = %d", mode, got)
		}
		{
			got := footprintPresentationFor(s, footprintAccessibility{ReduceTransparency: true}).BlurAppearance
			assert.Equalf(t, int(blurAppearanceSystem), got, "reduce transparency with appearance %d: BlurAppearance = %d, want system", mode, got)
		}
	}
	s := DefaultSettings()
	s.BlurAppearance = blurAppearanceDark
	{
		got := footprintPresentationFor(s, footprintAccessibility{}).BlurAppearance
		require.Equalf(t, int(blurAppearanceSystem), got, "without blur BlurAppearance = %d, want system", got)
	}
}
