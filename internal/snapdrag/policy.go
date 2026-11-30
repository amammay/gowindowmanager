package snapdrag

import "strings"

// sizeActions are the actions whose upstream category is .size, the ones that
// unsnap restoration can be suppressed for.
var sizeActions = map[string]bool{
	"almost-maximize": true,
	"maximize-height": true,
	"larger":          true,
	"smaller":         true,
	"larger-width":    true,
	"smaller-width":   true,
	"larger-height":   true,
	"smaller-height":  true,
}

// IsSizeAction reports whether the action is one of the .size actions.
func IsSizeAction(name string) bool { return sizeActions[name] }

// BundleIDHasPrefix reports whether the bundle identifier is available and starts
// with one of the prefixes. Upstream's starts(with:) matches an empty prefix too,
// but settings reject empty entries, so an empty prefix never reaches here.
func BundleIDHasPrefix(bundleID string, available bool, prefixes []string) bool {
	if !available {
		return false
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(bundleID, prefix) {
			return true
		}
	}
	return false
}
