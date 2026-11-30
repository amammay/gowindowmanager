package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/winanim"
)

// The drag-snap preview (the footprint) is drawn either as a flat fill, or with
// blur, as upstream's FootprintWindow does. This file is the pure part: it turns
// the footprint settings and the display's accessibility flags into the
// presentation the native panel draws. The appearance (dark or light) is only
// known to the native panel, so each value that depends on it has a light and a
// dark variant, indexed by footprintLight and footprintDark.

// footprintAccessibility is the display's accessibility state, which upstream
// reads from NSWorkspace each time the footprint is shown.
type footprintAccessibility struct {
	ReduceMotion       bool
	ReduceTransparency bool
}

// Upstream's footprint constants, from FootprintWindow.swift and Defaults.swift.
const (
	// footprintFadeInSeconds and footprintFadeOutSeconds are the fade durations.
	footprintFadeInSeconds  = 0.12
	footprintFadeOutSeconds = 0.09
	// footprintAlphaWithoutBlur and footprintAlphaWithBlur are the effective
	// footprintAlpha when it is unset: upstream's effectiveFootprintAlpha.
	footprintAlphaWithoutBlur = 0.3
	footprintAlphaWithBlur    = 0
	// footprintBorderWidthWithoutBlur and footprintBorderWidthWithBlur are the
	// border width when footprintBorderWidth is unset. Without blur it is the
	// FloatDefault of 2; with blur, FootprintStyle.borderWidth uses 1.
	footprintBorderWidthWithoutBlur = 2
	footprintBorderWidthWithBlur    = 1
)

// footprintLight and footprintDark index the values that depend on the appearance.
const (
	footprintLight = 0
	footprintDark  = 1
)

// footprintRGBA is a color with components from 0 to 1.
type footprintRGBA struct {
	Red, Green, Blue, Alpha float64
}

// footprintPresentation is what the native panel draws for one show.
type footprintPresentation struct {
	// UsesBlur is true when the preview is the blurred material. It is
	// blurRequested with reduceTransparency off.
	UsesBlur bool
	// Alpha is the opacity the content fades to: 1 with blur, where the tint
	// carries the alpha, and the clamped footprintAlpha without blur.
	Alpha float64
	// Fades is true when the show and hide fade. FadeInSeconds and FadeOutSeconds
	// are the durations, and are zero when Fades is false.
	Fades          bool
	FadeInSeconds  float64
	FadeOutSeconds float64
	// AnimationSeconds is the geometry transition duration. AnimationStart is
	// the first frame for a fresh preview; an empty frame starts at the target.
	AnimationSeconds float64
	AnimationStart   Rect
	// BorderWidth is the stroke width in points.
	BorderWidth float64
	// BlurAppearance is blurAppearance, 0 system, 1 light or 2 dark. It is system
	// when blur is not used, so the panel inherits the system appearance.
	BlurAppearance int
	// Fill is the fill color of each appearance. Its alpha is the tint: the
	// footprintAlpha with blur, and 1 without.
	Fill [2]footprintRGBA
	// Border is the stroke color of each appearance.
	Border [2]footprintRGBA
	// ShadowOpacity is the blur's shadow opacity of each appearance.
	ShadowOpacity [2]float64
}

// footprintPresentationFor is upstream's FootprintPresentation, with the fill,
// tint, stroke and shadow decisions of FootprintWindow.updateAppearance, except
// the dark detection, which is per appearance here.
func footprintPresentationFor(s SettingsSnapshot, a footprintAccessibility) footprintPresentation {
	usesBlur := s.FootprintBlur && !a.ReduceTransparency
	alpha := effectiveFootprintAlpha(s, usesBlur)
	p := footprintPresentation{
		UsesBlur:    usesBlur,
		Alpha:       footprintClamp(alpha),
		BorderWidth: effectiveFootprintBorderWidth(s, usesBlur),
	}
	tint := 1.0
	if usesBlur {
		// AppKit blur needs full window opacity; the configured alpha is the tint.
		p.Alpha = 1
		tint = footprintClamp(alpha)
		p.BlurAppearance = s.BlurAppearance
	}
	p.Fades = s.FootprintFade && !a.ReduceMotion && !a.ReduceTransparency
	if p.Fades {
		p.FadeInSeconds = footprintFadeInSeconds
		p.FadeOutSeconds = footprintFadeOutSeconds
	}
	if !a.ReduceMotion {
		// Rectangle's checkbox selects 0.75, which uses the shared preview duration.
		p.AnimationSeconds = (winanim.PreviewDecelerationDuration / 0.75) * s.FootprintAnimationDurationMultiplier
	}
	p.Fill = footprintFills(s.FootprintColor, usesBlur, tint)
	p.Border = footprintBorders(usesBlur)
	p.ShadowOpacity = [2]float64{footprintShadowOpacityLight, footprintShadowOpacityDark}
	return p
}

// footprintAnimationFrame interpolates the preview in the caller's coordinate space.
// elapsed is the fraction of the animation duration.
func footprintAnimationFrame(from, target Rect, elapsed float64) Rect {
	progress := winanim.PreviewDecelerationValue(elapsed)
	switch progress {
	case 0:
		return from
	case 1:
		return target
	}
	return Rect{
		X:      from.X + (target.X-from.X)*progress,
		Y:      from.Y + (target.Y-from.Y)*progress,
		Width:  from.Width + (target.Width-from.Width)*progress,
		Height: from.Height + (target.Height-from.Height)*progress,
	}
}

// footprintAnimationStart places the first logical point inside the target at
// the edge or corner that triggered the preview. Rect uses a top-left origin.
func footprintAnimationStart(target Rect, direction snaparea.Directional) Rect {
	x, y := target.X, target.Y
	width, height := min(1, target.Width), min(1, target.Height)
	switch direction {
	case snaparea.DirTopLeft:
	case snaparea.DirTop:
		x += target.Width / 2
	case snaparea.DirTopRight:
		x += target.Width
	case snaparea.DirLeft:
		y += target.Height / 2
	case snaparea.DirRight:
		x += target.Width
		y += target.Height / 2
	case snaparea.DirBottomLeft:
		y += target.Height
	case snaparea.DirBottom:
		x += target.Width / 2
		y += target.Height
	case snaparea.DirBottomRight:
		x += target.Width
		y += target.Height
	default:
		return Rect{}
	}
	return Rect{
		X:      min(x, target.X+target.Width-width),
		Y:      min(y, target.Y+target.Height-height),
		Width:  width,
		Height: height,
	}
}

// footprintShadowOpacityLight and footprintShadowOpacityDark are the blur
// shadow's opacity in each appearance.
const (
	footprintShadowOpacityLight = 0.42
	footprintShadowOpacityDark  = 0.65
)

// footprintFills returns the fill of each appearance. A set footprintColor is
// used in both. An unset color is white in light mode and black in dark mode
// with blur, and black otherwise. The tint replaces the color's own alpha.
func footprintFills(color *footprintColor, usesBlur bool, tint float64) [2]footprintRGBA {
	if color != nil {
		fill := footprintRGBA{Red: color.Red, Green: color.Green, Blue: color.Blue, Alpha: tint}
		return [2]footprintRGBA{fill, fill}
	}
	light := footprintRGBA{Alpha: tint}
	if usesBlur {
		light.Red, light.Green, light.Blue = 1, 1, 1
	}
	return [2]footprintRGBA{light, {Alpha: tint}}
}

// footprintBorders returns the stroke of each appearance. Without blur it is
// light gray in both, as upstream's NSColor.lightGray is. With blur it is a
// translucent gray that is darker in light mode.
func footprintBorders(usesBlur bool) [2]footprintRGBA {
	if !usesBlur {
		gray := footprintRGBA{Red: footprintLightGray, Green: footprintLightGray, Blue: footprintLightGray, Alpha: 1}
		return [2]footprintRGBA{gray, gray}
	}
	return [2]footprintRGBA{
		{Red: 0.35, Green: 0.35, Blue: 0.35, Alpha: 0.35},
		{Red: 0.7, Green: 0.7, Blue: 0.7, Alpha: 0.35},
	}
}

// footprintLightGray is NSColor.lightGray's gray level, 2/3.
const footprintLightGray = 2.0 / 3.0

// effectiveFootprintAlpha is upstream's effectiveFootprintAlpha(usesBlur:): the
// footprintAlpha when set, and otherwise 0 with blur and 0.3 without.
func effectiveFootprintAlpha(s SettingsSnapshot, usesBlur bool) float64 {
	if s.FootprintAlpha != nil {
		return *s.FootprintAlpha
	}
	if usesBlur {
		return footprintAlphaWithBlur
	}
	return footprintAlphaWithoutBlur
}

// effectiveFootprintBorderWidth is the stroke width: the footprintBorderWidth
// clamped to be non-negative, or the unset value, which is 1 with blur and 2
// without, as upstream's FootprintStyle.borderWidth and FloatDefault give.
func effectiveFootprintBorderWidth(s SettingsSnapshot, usesBlur bool) float64 {
	if s.FootprintBorderWidth == nil {
		if usesBlur {
			return footprintBorderWidthWithBlur
		}
		return footprintBorderWidthWithoutBlur
	}
	return max(0, *s.FootprintBorderWidth)
}

// footprintClamp limits v to [0, 1], as upstream's min(1, max(0, alpha)) does.
func footprintClamp(v float64) float64 {
	return min(1, max(0, v))
}
