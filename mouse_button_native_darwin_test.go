//go:build darwin && cgo

package main

import "testing"

// TestMouseButtonRouterCMatchesGo runs the router table through the C copy that the
// active tap calls, so the two decision rules cannot drift apart.
func TestMouseButtonRouterCMatchesGo(t *testing.T) {
	var held uint32
	for _, c := range mouseRouteSequence {
		got, index := nativeMouseRoute(c.event, c.button, c.mods, mouseRouteBindings, &held)
		if got != c.want || index != c.index {
			t.Errorf("%s: C returned (%d, %d); want (%d, %d)", c.name, got, index, c.want, c.index)
		}
	}
	if held != 0 {
		t.Errorf("C held = %#x after the sequence; want none", held)
	}
}

// TestMouseButtonNativeBindingCapacity checks the native side without installing a tap.
func TestMouseButtonNativeBindingCapacity(t *testing.T) {
	over := make([]mouseButtonBinding, mouseButtonBindingCapacity+1)
	if err := (darwinMouseButtons{}).Bind(over); err == nil {
		t.Fatalf("binding %d shortcuts was accepted", len(over))
	}
	if (darwinMouseButtons{}).Held() {
		t.Fatal("no tap is installed, yet a press is held")
	}
	if _, ok := (darwinMouseButtons{}).Take(); ok {
		t.Fatal("take returned a press with no tap installed")
	}
}
