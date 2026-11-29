//go:build darwin && cgo

package main

/*
#include "native_darwin.h"
*/
import "C"

// darwinFootprint is the drag-snap preview overlay. The panel lives in
// native_footprint_darwin.m, so this type holds no state.
type darwinFootprint struct{}

func newSnapFootprintNative() snapFootprintNative { return darwinFootprint{} }

//export rg_footprint_interpolate
func rg_footprint_interpolate(from, target C.RGRect, elapsed C.double, out *C.RGRect) {
	frame := footprintAnimationFrame(rectFromNative(from), rectFromNative(target), float64(elapsed))
	*out = C.RGRect{x: C.double(frame.X), y: C.double(frame.Y), w: C.double(frame.Width), h: C.double(frame.Height)}
}

func (darwinFootprint) Show(frame Rect, p footprintPresentation) {
	var style C.RGFootprintStyle
	style.usesBlur = C.bool(p.UsesBlur)
	style.alpha = C.double(p.Alpha)
	style.fadeIn = C.double(p.FadeInSeconds)
	style.fadeOut = C.double(p.FadeOutSeconds)
	style.animationSeconds = C.double(p.AnimationSeconds)
	start := p.AnimationStart
	style.animationStart = C.RGRect{x: C.double(start.X), y: C.double(start.Y), w: C.double(start.Width), h: C.double(start.Height)}
	style.borderWidth = C.double(p.BorderWidth)
	style.blurAppearance = C.int(p.BlurAppearance)
	for i := range 2 {
		style.fill[i] = footprintColorC(p.Fill[i])
		style.border[i] = footprintColorC(p.Border[i])
		style.shadowOpacity[i] = C.double(p.ShadowOpacity[i])
	}
	C.rg_footprint_show(C.double(frame.X), C.double(frame.Y), C.double(frame.Width), C.double(frame.Height), style)
}

// footprintColorC converts a footprint color to its C form.
func footprintColorC(c footprintRGBA) C.RGFootprintColor {
	return C.RGFootprintColor{red: C.double(c.Red), green: C.double(c.Green), blue: C.double(c.Blue), alpha: C.double(c.Alpha)}
}

// Accessibility reads the display's reduce-motion and reduce-transparency flags.
func (darwinFootprint) Accessibility() footprintAccessibility {
	var reduceMotion, reduceTransparency C.bool
	C.rg_footprint_accessibility(&reduceMotion, &reduceTransparency)
	return footprintAccessibility{ReduceMotion: bool(reduceMotion), ReduceTransparency: bool(reduceTransparency)}
}

func (darwinFootprint) Hold(windowID uint32) bool {
	return bool(C.rg_footprint_hold(C.uint32_t(windowID)))
}

func (darwinFootprint) Hide() { C.rg_footprint_hide() }

func (darwinFootprint) Close() { C.rg_footprint_close() }

// hapticAlignment performs the alignment haptic that upstream plays when a drag
// enters a new snap zone.
func hapticAlignment() { C.rg_haptic_alignment() }
