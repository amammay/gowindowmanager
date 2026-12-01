package localize

import (
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// placeholderPattern is the placeholder syntax the generator checks: printf
// specifiers, and the frontmost.app placeholder that the status menu replaces.
var placeholderPattern = regexp.MustCompile(`%(?:\d+\$)?[-+ 0#]*\d*(?:\.\d+)?(?:hh|h|ll|l|z|t|j|q|L)?[@dDuUxXoOfeEgGcCsSpaiF]|frontmost\.app`)

var positionPattern = regexp.MustCompile(`%\d+\$`)

func sortedPlaceholders(text string) []string {
	found := placeholderPattern.FindAllString(text, -1)
	for i := range found {
		found[i] = positionPattern.ReplaceAllString(found[i], "%")
	}
	slices.Sort(found)
	return found
}

func TestLocalizeLooksUpTranslations(t *testing.T) {
	cases := []struct {
		language, key, want string
	}{
		{"de", "Enable Todo Mode", "To-do-Modus aktivieren"},
		// Upstream 2.0.5 (600ad7b) changed this Japanese string.
		{"ja", "Reflow Todo", "Todoモードを再設定"},
		{"zh-Hans", "Recommended", "推荐"},
		// Right-to-left: the text is returned as stored, the layout is not changed here.
		{"ar", "Authorize…", "تفويض ..."},
		{"ar", "Recommended", "مُستَحسَن"},
		{"pt-BR", "Move to Center", "Centralizar"},
		{"de", "Move to Center", "Zentrieren"},
		// Upstream's German "do nothing" is needs_review, which Xcode ships.
		{"de", "do nothing", "Nichts tun"},
		{"es", "Behavior", "Comportamiento"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			{
				got := TextIn(tc.language, tc.key)
				assert.Equalf(t, tc.want, got, "TextIn(%q, %q) = %q; want %q", tc.language, tc.key, got, tc.want)
			}
		})
	}
}

func TestLocalizeFallsBackToEnglish(t *testing.T) {
	// English is the key itself, and a key with no translation shows it.
	{
		got := TextIn("", "Enable Todo Mode")
		require.Equalf(t, string("Enable Todo Mode"), got, "English text = %q", got)
	}
	// Upstream has no German for these two, so the German window shows English.
	for _, key := range []string{"Behavior", "App Settings"} {
		{
			got := TextIn("de", key)
			assert.Equalf(t, key, got, "TextIn(de, %q) = %q; upstream has no German, want English", key, got)
		}
	}
	{
		got := TextIn("de", "Launch at Login")
		require.Equalf(t, string("Launch at Login"), got, "key without a catalog entry = %q", got)
	}
	{
		got := TextIn("xx", "Enable Todo Mode")
		require.Equalf(t, string("Enable Todo Mode"), got, "language without a row = %q", got)
	}
}

// Strings that upstream completed or corrected up to 2.0.5.
func TestUpstreamTranslationsUpTo205(t *testing.T) {
	for _, language := range []string{"ja", "it", "pt-BR", "es"} {
		for _, key := range []string{"First Vertical Sixth", "Last Vertical Sixth", "Extra", "Todo Side Left", "Todo Side Right"} {
			assert.Truef(t, slices.ContainsFunc(localizationTable[key], func(row localizedText) bool { return row.language == language }), "%q has no %s translation", key, language)
		}
	}
	for _, key := range []string{"Extra", "Ninths (3x3)", "Twelfths (3x4)", "Sixteenths (4x4)"} {
		{
			got := TextIn("ja", key)
			assert.NotEqualf(t, key, got, "%q has no ja translation", key)
		}
	}
	cases := []struct{ language, key, want string }{
		{"it", "Move to Center", "Sposta al centro"},
		{"zh-Hans", "Settings…", "设置…"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			{
				got := TextIn(tc.language, tc.key)
				assert.Equalf(t, tc.want, got, "TextIn(%q, %q) = %q; want %q", tc.language, tc.key, got, tc.want)
			}
		})
	}
}

func TestDroppedTranslationsShowEnglish(t *testing.T) {
	// The Lithuanian and Russian translations of the frontmost.app title lost the
	// placeholder, so the generator dropped them and they show the English template.
	for _, language := range []string{"lt", "ru"} {
		{
			got := TextIn(language, "Use frontmost.app as Todo App")
			assert.Equalf(t, string("Use frontmost.app as Todo App"), got, "TextIn(%q) = %q; want the English template", language, got)
		}
	}
}

func TestResolveLanguage(t *testing.T) {
	cases := []struct {
		preferred []string
		want      string
	}{
		{nil, ""},
		{[]string{""}, ""},
		{[]string{"xx"}, ""},
		{[]string{"xx-YY", "fr-CA"}, "fr"},
		// English before any other language in the list is English.
		{[]string{"en-US", "de-DE"}, ""},
		{[]string{"en-GB"}, "en-GB"},
		{[]string{"de-AT"}, "de"},
		{[]string{"de_DE"}, "de"},
		{[]string{"ca-ES"}, "ca-ES"},
		{[]string{"ca-FR"}, "ca"},
		{[]string{"pt-BR"}, "pt-BR"},
		{[]string{"pt-PT"}, "pt-PT"},
		{[]string{"pt"}, "pt-BR"},
		{[]string{"pt-AO"}, "pt-BR"},
		{[]string{"es-MX"}, "es"},
		{[]string{"es-419"}, "es-419"},
		{[]string{"nb-NO"}, "nb"},
		{[]string{"no-NO"}, "nb"},
		{[]string{"sv-FI"}, "sv-SE"},
		{[]string{"ar-SA"}, "ar"},
		{[]string{"ja-JP"}, "ja"},
		{[]string{"ko-KR"}, "ko"},
		{[]string{"zh-Hans-CN"}, "zh-Hans"},
		{[]string{"zh-CN"}, "zh-Hans"},
		{[]string{"zh"}, "zh-Hans"},
		{[]string{"zh-TW"}, "zh-Hant"},
		{[]string{"zh-Hant-TW"}, "zh-Hant"},
		{[]string{"zh-HK"}, "zh-Hant-HK"},
		{[]string{"zh-MO"}, "zh-Hant"},
		// The first language that matches wins, not the first supported one.
		{[]string{"xx", "ja-JP", "de"}, "ja"},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			{
				got := resolveLanguage(tc.preferred)
				assert.Equalf(t, tc.want, got, "resolveLanguage(%q) = %q; want %q", tc.preferred, got, tc.want)
			}
		})
	}
}

func TestLocalizationTableUsesCatalogLanguages(t *testing.T) {
	for key, rows := range localizationTable {
		assert.NotEmptyf(t, rows, "%q has no rows", key)
		seen := map[string]bool{}
		for _, row := range rows {
			assert.Truef(t, slices.Contains(localizationLanguages, row.language), "%q has a row for %q, which is not a catalog language", key, row.language)
			assert.Falsef(t, seen[row.language], "%q has two rows for %q", key, row.language)
			seen[row.language] = true
			assert.NotEqualf(t, string(""), row.text, "%q [%s] is empty", key, row.language)
			assert.NotEqualf(t, string("en"), row.language, "%q has an English row; English is the key itself", key)
		}
	}
}

func TestLocalizationPlaceholdersMatchSource(t *testing.T) {
	for key, rows := range localizationTable {
		want := sortedPlaceholders(key)
		for _, row := range rows {
			{
				got := sortedPlaceholders(row.text)
				assert.Equalf(t, want, got, "%q [%s] has placeholders %q; the key has %q", key, row.language, got, want)
			}
		}
	}
	// The status menu needs its templates to carry the placeholder in every language
	// that has one, or the application name would not be filled in.
	for _, key := range []string{"Ignore frontmost.app", "Use frontmost.app as Todo App"} {
		for _, row := range localizationTable[key] {
			assert.Containsf(t, row.text, "frontmost.app", "%q [%s] lost the frontmost.app placeholder: %q", key, row.language, row.text)
		}
	}
}

func TestFormatObjectArgumentsPositions(t *testing.T) {
	{
		got := Format("%2$@ then %1$@", "a", "b")
		require.Equalf(t, string("b then a"), got, "positional = %q", got)
	}
	{
		got := Format("%@ %@ %@", "a", "b")
		require.Equalf(t, string("a b "), got, "missing = %q", got)
	}
}

// TestEnglishOnlyKeysHaveNoTranslation keeps the allowlist honest: a key listed as
// English-only must not have translations in the table, and every other listed key
// must have some.
func TestEnglishOnlyKeysHaveNoTranslation(t *testing.T) {
	listed := map[string]bool{}
	for _, key := range englishOnlyKeys {
		listed[key] = true
		assert.Truef(t, slices.Contains(localizationKeys, key), "englishOnlyKeys has %q, which is not in localizationKeys", key)
		assert.Emptyf(t, localizationTable[key], "%q is listed as English-only but upstream has translations; remove it from englishOnlyKeys", key)
	}
	for _, key := range localizationKeys {
		assert.Falsef(t, !listed[key] && len(localizationTable[key]) == 0, "localization key %q has no translations: add it to englishOnlyKeys if upstream lacks them", key)
	}
}
