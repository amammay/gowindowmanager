//go:build darwin && cgo

package main

import "testing"

// These tests call the window animation natives with no window, so they touch no live
// Accessibility state. They check that a released or nil handle reports an AXError, as the
// element expects, rather than reaching Accessibility with a dangling reference.
func TestWindowAnimationRawNilHandleReportsAnAXError(t *testing.T) {
	r := &darwinWindowRaw{}
	if _, res := r.position(); res == winAnimAXSuccess {
		t.Fatal("position of a nil handle reported success")
	}
	if _, res := r.size(); res == winAnimAXSuccess {
		t.Fatal("size of a nil handle reported success")
	}
	if _, res := r.geometry(); res == winAnimAXSuccess {
		t.Fatal("geometry of a nil handle reported success")
	}
	if res := r.writePosition(winAnimPoint{X: 1, Y: 1}); res == winAnimAXSuccess {
		t.Fatal("writing the position of a nil handle reported success")
	}
	if res := r.writeSize(winAnimSize{Width: 1, Height: 1}); res == winAnimAXSuccess {
		t.Fatal("writing the size of a nil handle reported success")
	}
	if _, ok := r.fullScreen(); ok {
		t.Fatal("full-screen state of a nil handle was readable")
	}
	if _, ok := r.minimumSize(); ok {
		t.Fatal("minimum size of a nil handle was readable")
	}
	r.release()
	r.release()
}

func TestWindowAnimationServerFrameOfNoWindowIsAbsent(t *testing.T) {
	if _, ok := windowServerFrame(0); ok {
		t.Fatal("window 0 is listed by the window server")
	}
}
