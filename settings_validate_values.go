package main

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// validateFinite rejects NaN and infinite values, naming the key.
func validateFinite(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("%s must be a finite number", name)
	}
	return nil
}

// validateLength rejects non-finite and negative values, naming the key.
func validateLength(name string, value float64) error {
	if err := validateFinite(name, value); err != nil {
		return err
	}
	if value < 0 {
		return fmt.Errorf("%s must not be negative", name)
	}
	return nil
}

// validateBundleIDKeys checks the bundle identifier lists held by keys, in
// order, and replaces each with its copy.
func validateBundleIDKeys(settings *SettingsSnapshot, keys ...string) error {
	for _, key := range keys {
		ids := settingsField(settings, key).(*[]string)
		valid, err := validateBundleIDList(key, *ids)
		if err != nil {
			return err
		}
		*ids = valid
	}
	return nil
}

// validateBundleIDList rejects empty entries, entries with surrounding white
// space and duplicates, naming the key in each message. It returns a copy.
func validateBundleIDList(name string, ids []string) ([]string, error) {
	seen := make(map[string]bool, len(ids))
	for _, bundleID := range ids {
		if !validBundleID(bundleID) {
			return nil, fmt.Errorf("%s entries must be non-empty bundle identifiers without surrounding whitespace", name)
		}
		if seen[bundleID] {
			return nil, fmt.Errorf("%s contains duplicate bundle identifier %q", name, bundleID)
		}
		seen[bundleID] = true
	}
	return append([]string{}, ids...), nil
}

// validBundleID is the bundle identifier rule shared by every bundle identifier
// setting: non-empty, with no surrounding white space.
func validBundleID(bundleID string) bool {
	return bundleID != "" && utf8.ValidString(bundleID) && strings.TrimSpace(bundleID) == bundleID
}
