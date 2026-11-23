//go:build darwin && cgo

package main

import (
	"os"
	"testing"
	"time"
)

// TestProcessLaunchTimeOfThisProcess reads the launch time of the test process through the
// native layer: it must be readable, stable across reads, and in the past.
func TestProcessLaunchTimeOfThisProcess(t *testing.T) {
	first, ok := processLaunchTime(os.Getpid())
	if !ok || first <= 0 {
		t.Fatalf("launch time of this process = %v, readable %v", first, ok)
	}
	second, ok := processLaunchTime(os.Getpid())
	if !ok || second != first {
		t.Fatalf("second read = %v, readable %v; want %v", second, ok, first)
	}
	if now := float64(time.Now().UnixNano()) / 1e9; first >= now {
		t.Fatalf("launch time %v is not before now %v", first, now)
	}
}
