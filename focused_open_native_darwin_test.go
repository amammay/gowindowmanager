//go:build darwin && cgo

package main

import (
	"errors"
	"testing"
)

// A window that cannot be found because there is none is a skip (exit 3). A read
// that failed is an error (exit 2), and a refused one is not authorized (exit 4).
// The classification reads no window.
func TestFocusedFailureExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		axError int
		want    int
	}{
		{"success without a window", 0, exitSkipped},
		{"no value", -25212, exitSkipped},
		{"attribute unsupported", -25205, exitSkipped},
		{"busy application", -25204, exitFailed},
		{"application quit", -25202, exitFailed},
		{"generic failure", -25200, exitFailed},
		{"not implemented", -25208, exitFailed},
		{"API disabled", -25211, exitNotAuthorized},
	} {
		err := focusedFailure(tc.axError)
		if got := exitCodeFor(err); got != tc.want {
			t.Errorf("%s: exit %d, want %d (%v)", tc.name, got, tc.want, err)
		}
		var skip *skippedActionError
		if got := errors.As(err, &skip); got != (tc.want == exitSkipped) {
			t.Errorf("%s: skipped = %v (%v)", tc.name, got, err)
		}
	}
}
