package main

import (
	"strings"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// urlTaskAlertText returns the localized title, message and button titles of the
// confirmation alert for an execute-task URL (upstream's "Allow Rectangle URL action?").
func urlTaskAlertText(action, bundleID string) (title, message, allow, cancel string) {
	return localize.Text("Allow Rectangle URL action?"),
		localize.Format(localize.Text("An external source asked Rectangle to perform \"%@\" on app bundle id \"%@\". Allow?"), action, bundleID),
		localize.Text("Allow"), localize.Text("Cancel")
}

// languageEnvironmentVariable overrides the preferred languages of one listener, as a
// comma-separated list in preference order (for example "de,en"). The command line
// does not accept Cocoa's -AppleLanguages argument, so this is the way to start a
// listener in another language, for live checks.
const languageEnvironmentVariable = "GOWINDOWMANAGER_LANGUAGES"

// desktopLanguages returns the preferred languages of the listener: the override when
// set, otherwise the system's list.
func desktopLanguages(override string) []string {
	var preferred []string
	for _, tag := range strings.Split(override, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			preferred = append(preferred, tag)
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return preferredLanguages()
}
