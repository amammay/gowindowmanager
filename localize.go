package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Localization of the desktop UI (issue #21). The strings come from upstream
// Rectangle's String Catalog, as generated into localizations_gen.go. The catalog's
// English text is the key, so English needs no table: the empty language is English.
// The CLI, the --config file and the action names stay English, and only the status
// menu, the minimum size notice and the welcome window are localized.
//
// The language is resolved once per listener from the user's preferred languages, in
// macOS's order (see setDisplayLanguage). It is English until then, so tests and the
// CLI are deterministic.

// displayLanguage is the catalog language code the desktop UI shows, or "" for
// English.
var displayLanguage string

// setDisplayLanguage resolves the desktop UI language from the user's preferred
// languages, in order, and keeps it for the process.
func setDisplayLanguage(preferred []string) {
	displayLanguage = resolveLanguage(preferred)
}

// localizeObserver, when set by a test, sees every key localize is asked for. The
// catalog coverage test uses it to find keys that localize_keys.go does not list.
var localizeObserver func(key string)

// localize returns the desktop UI text for key in the display language.
func localize(key string) string {
	if localizeObserver != nil {
		localizeObserver(key)
	}
	return localizeIn(displayLanguage, key)
}

// localizeIn returns the text for key in language, a catalog language code or "" for
// English. A key without a translation in that language shows its English text, as
// the String Catalog does.
func localizeIn(language, key string) string {
	if language != "" {
		for _, translation := range localizationTable[key] {
			if translation.language == language {
				return translation.text
			}
		}
	}
	if english, ok := englishTexts[key]; ok {
		return english
	}
	return key
}

// localizedText is one translation of a key, with its catalog language code.
type localizedText struct {
	language string
	text     string
}

// The Ignore and Use as Todo App titles keep upstream's frontmost.app placeholder in
// every language. The status menu replaces it with the frontmost application's name when
// it opens, as upstream's AppDelegate does; see rg_status_set_menu in
// native_statusmenu_darwin.m.

// languageAliases maps a language that the catalog has no entry for to the catalog
// language that macOS uses for it. Chinese is handled in matchLanguage.
var languageAliases = map[string]string{
	"no": "nb",
	"pt": "pt-BR",
}

// resolveLanguage returns the catalog language code for the first preferred language
// that matches one, or "" for English. English matches before any language after it,
// as it does in macOS's list, because English is the source language.
func resolveLanguage(preferred []string) string {
	for _, tag := range preferred {
		if language, ok := matchLanguage(tag); ok {
			return language
		}
	}
	return ""
}

// matchLanguage matches one preferred language tag, such as pt-BR, zh-Hant-TW or en-US,
// to a catalog language. It tries, in order: the tag itself, then the tag with its
// trailing subtags dropped one at a time (so es-MX gives es, and zh-Hant-TW gives
// zh-Hant), then an alias, then the only catalog variant of the language, when there is
// exactly one (so sv-FI gives sv-SE). Chinese without a script gets Hant for Taiwan,
// Hong Kong and Macao, and Hans elsewhere. A match to English returns "" with ok true.
func matchLanguage(tag string) (string, bool) {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"), "-")
	if parts[0] == "" {
		return "", false
	}
	parts[0] = strings.ToLower(parts[0])
	if parts[0] == "zh" {
		parts = zhWithScript(parts)
	}
	for n := len(parts); n >= 1; n-- {
		if language, ok := catalogLanguage(strings.Join(parts[:n], "-")); ok {
			return englishOrLanguage(language), true
		}
	}
	if alias, ok := languageAliases[parts[0]]; ok {
		return englishOrLanguage(alias), true
	}
	var variants []string
	for _, language := range localizationLanguages {
		if strings.EqualFold(strings.SplitN(language, "-", 2)[0], parts[0]) {
			variants = append(variants, language)
		}
	}
	if len(variants) == 1 {
		return englishOrLanguage(variants[0]), true
	}
	return "", false
}

// zhWithScript gives a Chinese tag its script, which macOS implies from the region.
func zhWithScript(parts []string) []string {
	switch {
	case len(parts) == 1:
		return []string{"zh", "Hans"}
	case len(parts) == 2 && len(parts[1]) == 2:
		script := "Hans"
		switch strings.ToUpper(parts[1]) {
		case "TW", "HK", "MO":
			script = "Hant"
		}
		return []string{"zh", script, parts[1]}
	}
	return parts
}

// catalogLanguage finds the catalog language code equal to tag, ignoring case.
func catalogLanguage(tag string) (string, bool) {
	for _, language := range localizationLanguages {
		if strings.EqualFold(language, tag) {
			return language, true
		}
	}
	return "", false
}

// englishOrLanguage returns "" for the English catalog entry, which is the source text.
func englishOrLanguage(language string) string {
	if language == "en" {
		return ""
	}
	return language
}

var objcArgumentPattern = regexp.MustCompile(`%(?:(\d+)\$)?@`)

// formatObjectArguments fills the %@ and %n$@ placeholders of a catalog string with
// args, in order for plain %@ and by position for %n$@, as Foundation's
// stringWithFormat does. A placeholder without an argument is left empty.
func formatObjectArguments(format string, args ...string) string {
	next := 0
	return objcArgumentPattern.ReplaceAllStringFunc(format, func(match string) string {
		index := next
		if m := objcArgumentPattern.FindStringSubmatch(match); m[1] != "" {
			index, _ = strconv.Atoi(m[1])
			index--
		} else {
			next++
		}
		if index < 0 || index >= len(args) {
			return ""
		}
		return args[index]
	})
}

// urlTaskAlertText returns the localized title, message and button titles of the
// confirmation alert for an execute-task URL (upstream's "Allow Rectangle URL action?").
func urlTaskAlertText(action, bundleID string) (title, message, allow, cancel string) {
	return localize("Allow Rectangle URL action?"),
		formatObjectArguments(localize("An external source asked Rectangle to perform \"%@\" on app bundle id \"%@\". Allow?"), action, bundleID),
		localize("Allow"), localize("Cancel")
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
