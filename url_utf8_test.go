package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A percent escape can decode to bytes that are not UTF-8, which would reach the
// confirmation alert. Such an identifier names no application.
func TestParseURLRejectsInvalidUTF8BundleID(t *testing.T) {
	for _, raw := range []string{
		"gowindowmanager://execute-task?name=ignore-app&app-bundle-id=%FF",
		"rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.%E7%AA",
	} {
		{
			req, err := ParseURL(raw)
			assert.Errorf(t, err, "ParseURL(%q) accepted bundle id %q", raw, req.BundleID)
		}
	}
}
