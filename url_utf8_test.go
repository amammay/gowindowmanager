package main

import "testing"

// A percent escape can decode to bytes that are not UTF-8, which would reach the
// confirmation alert. Such an identifier names no application.
func TestParseURLRejectsInvalidUTF8BundleID(t *testing.T) {
	for _, raw := range []string{
		"gowindowmanager://execute-task?name=ignore-app&app-bundle-id=%FF",
		"rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.%E7%AA",
	} {
		if req, err := ParseURL(raw); err == nil {
			t.Errorf("ParseURL(%q) accepted bundle id %q", raw, req.BundleID)
		}
	}
}
