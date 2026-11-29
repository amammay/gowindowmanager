package main

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// withDisplayLanguage sets the desktop UI language for one test, and restores the
// English default afterwards.
func withDisplayLanguage(t *testing.T, language string) {
	t.Helper()
	previous := displayLanguage
	displayLanguage = language
	t.Cleanup(func() { displayLanguage = previous })
}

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
		if got := localizeIn(tc.language, tc.key); got != tc.want {
			t.Errorf("localizeIn(%q, %q) = %q; want %q", tc.language, tc.key, got, tc.want)
		}
	}
}

func TestLocalizeFallsBackToEnglish(t *testing.T) {
	// English is the key itself, and a key with no translation shows it.
	if got := localizeIn("", "Enable Todo Mode"); got != "Enable Todo Mode" {
		t.Fatalf("English text = %q", got)
	}
	// Upstream has no German for these two, so the German window shows English.
	for _, key := range []string{"Behavior", "App Settings"} {
		if got := localizeIn("de", key); got != key {
			t.Errorf("localizeIn(de, %q) = %q; upstream has no German, want English", key, got)
		}
	}
	if got := localizeIn("de", "Launch at Login"); got != "Launch at Login" {
		t.Fatalf("key without a catalog entry = %q", got)
	}
	if got := localizeIn("xx", "Enable Todo Mode"); got != "Enable Todo Mode" {
		t.Fatalf("language without a row = %q", got)
	}
}

// The Todo side options have their own keys, as upstream's 8ab33d0: they read Left and
// Right in English, while a language can word the half actions differently.
func TestTodoSideHasItsOwnStrings(t *testing.T) {
	cases := []struct{ language, left, right, leftHalf, rightHalf string }{
		{"", "Left", "Right", "Left", "Right"},
		{"zh-Hans", "左侧", "右侧", "左半屏", "右半屏"},
		{"ja", "左", "右", "左", "右"},
		// A language without a row for the new keys shows their English text.
		{"xx", "Left", "Right", "Left", "Right"},
	}
	for _, tc := range cases {
		got := [4]string{localizeIn(tc.language, "Todo Side Left"), localizeIn(tc.language, "Todo Side Right"), localizeIn(tc.language, "Left"), localizeIn(tc.language, "Right")}
		if want := [4]string{tc.left, tc.right, tc.leftHalf, tc.rightHalf}; got != want {
			t.Errorf("%q: Todo side and half names = %q; want %q", tc.language, got, want)
		}
	}
	for language, want := range map[string][]string{"": {"Left", "Right"}, "zh-Hans": {"左侧", "右侧"}} {
		withDisplayLanguage(t, language)
		settings := menuTestSettings()
		settings.Todo = true
		var titles []string
		for _, tab := range settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}).Tabs {
			for _, control := range tab.Controls {
				if control.ID == settingsIDTodoSidebarSide {
					for _, option := range control.Options {
						titles = append(titles, option.Title)
					}
				}
			}
		}
		if !reflect.DeepEqual(titles, want) {
			t.Errorf("%q: Todo side options = %q; want %q", language, titles, want)
		}
	}
}

// Strings that upstream completed or corrected up to 2.0.5.
func TestUpstreamTranslationsUpTo205(t *testing.T) {
	for _, language := range []string{"ja", "it", "pt-BR", "es"} {
		for _, key := range []string{"First Vertical Sixth", "Last Vertical Sixth", "Extra", "Todo Side Left", "Todo Side Right"} {
			if !slices.ContainsFunc(localizationTable[key], func(row localizedText) bool { return row.language == language }) {
				t.Errorf("%q has no %s translation", key, language)
			}
		}
	}
	for _, key := range []string{"Extra", "Ninths (3x3)", "Twelfths (3x4)", "Sixteenths (4x4)"} {
		if got := localizeIn("ja", key); got == key {
			t.Errorf("%q has no ja translation", key)
		}
	}
	cases := []struct{ language, key, want string }{
		{"it", "Move to Center", "Sposta al centro"},
		{"zh-Hans", "Settings…", "设置…"},
	}
	for _, tc := range cases {
		if got := localizeIn(tc.language, tc.key); got != tc.want {
			t.Errorf("localizeIn(%q, %q) = %q; want %q", tc.language, tc.key, got, tc.want)
		}
	}
}

func TestDroppedTranslationsShowEnglish(t *testing.T) {
	// The Lithuanian and Russian translations of the frontmost.app title lost the
	// placeholder, so the generator dropped them and they show the English template.
	for _, language := range []string{"lt", "ru"} {
		if got := localizeIn(language, "Use frontmost.app as Todo App"); got != "Use frontmost.app as Todo App" {
			t.Errorf("localizeIn(%q) = %q; want the English template", language, got)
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
		if got := resolveLanguage(tc.preferred); got != tc.want {
			t.Errorf("resolveLanguage(%q) = %q; want %q", tc.preferred, got, tc.want)
		}
	}
}

func TestLocalizationTableUsesCatalogLanguages(t *testing.T) {
	for key, rows := range localizationTable {
		if len(rows) == 0 {
			t.Errorf("%q has no rows", key)
		}
		seen := map[string]bool{}
		for _, row := range rows {
			if !slices.Contains(localizationLanguages, row.language) {
				t.Errorf("%q has a row for %q, which is not a catalog language", key, row.language)
			}
			if seen[row.language] {
				t.Errorf("%q has two rows for %q", key, row.language)
			}
			seen[row.language] = true
			if row.text == "" {
				t.Errorf("%q [%s] is empty", key, row.language)
			}
			if row.language == "en" {
				t.Errorf("%q has an English row; English is the key itself", key)
			}
		}
	}
}

func TestLocalizationPlaceholdersMatchSource(t *testing.T) {
	for key, rows := range localizationTable {
		want := sortedPlaceholders(key)
		for _, row := range rows {
			if got := sortedPlaceholders(row.text); !reflect.DeepEqual(got, want) {
				t.Errorf("%q [%s] has placeholders %q; the key has %q", key, row.language, got, want)
			}
		}
	}
	// The status menu needs its templates to carry the placeholder in every language
	// that has one, or the application name would not be filled in.
	for _, key := range []string{"Ignore frontmost.app", "Use frontmost.app as Todo App"} {
		for _, row := range localizationTable[key] {
			if !strings.Contains(row.text, "frontmost.app") {
				t.Errorf("%q [%s] lost the frontmost.app placeholder: %q", key, row.language, row.text)
			}
		}
	}
}

func TestStatusMenuEntriesInEnglishAreUnchanged(t *testing.T) {
	withDisplayLanguage(t, "")
	menu := menuBarEntries(menuTestSettings())
	titles := map[int]string{}
	for _, e := range menu {
		if e.Kind == menuEntryItem {
			titles[e.Tag] = e.Title
		}
	}
	want := map[int]string{
		menuTagIgnoreApp:     "Ignore frontmost.app",
		menuTagTodoMode:      "Enable Todo Mode",
		menuTagUseTodoApp:    "Use frontmost.app as Todo App",
		menuTagUseTodoWindow: "Use as Todo Window",
		menuTagReflowTodo:    "Reflow Todo",
		menuTagLaunchAtLogin: "Launch at Login",
		menuTagQuit:          "Quit gowindowmanager",
	}
	for tag, title := range want {
		if titles[tag] != title {
			t.Errorf("tag %d title = %q; want %q", tag, titles[tag], title)
		}
	}
	if got := unauthorizedMenuEntries()[0].Title; got != "Not Authorized to Control Your Computer" {
		t.Errorf("unauthorized notice = %q", got)
	}
}

func TestStatusMenuEntriesInGerman(t *testing.T) {
	withDisplayLanguage(t, "de")
	menu := menuBarEntries(menuTestSettings())
	titles := map[int]string{}
	var windowTitles []string
	for _, e := range menu {
		if e.Kind == menuEntryItem {
			titles[e.Tag] = e.Title
			if e.Tag >= menuTagWindowActionBase && e.Tag < menuTagSubmenuBase {
				windowTitles = append(windowTitles, e.Title)
			}
		}
	}
	want := map[int]string{
		// The frontmost.app template stays for the native menu to fill in.
		menuTagIgnoreApp:     "frontmost.app ignorieren",
		menuTagTodoMode:      "To-do-Modus aktivieren",
		menuTagUseTodoApp:    "Verwende frontmost.app als To-do-Anwendung",
		menuTagUseTodoWindow: "Als To-do-Fenster verwenden",
		menuTagReflowTodo:    "To-do neu ausrichten",
		menuTagQuit:          "gowindowmanager beenden",
	}
	for tag, title := range want {
		if titles[tag] != title {
			t.Errorf("tag %d title = %q; want %q", tag, titles[tag], title)
		}
	}
	// The brand word in Quit is this CLI's name, and Launch at Login stays English
	// because the catalog has no entry for it.
	if titles[menuTagLaunchAtLogin] != "Launch at Login" {
		t.Errorf("Launch at Login = %q", titles[menuTagLaunchAtLogin])
	}
	if !slices.Contains(windowTitles, "Zentrieren") {
		t.Errorf("window actions in German do not include Zentrieren: %q", windowTitles)
	}
}

func TestUnauthorizedMenuInJapanese(t *testing.T) {
	withDisplayLanguage(t, "ja")
	entries := unauthorizedMenuEntries()
	if entries[0].Title != "コンピューターを制御する権限がありません" || entries[1].Title != "許可…" {
		t.Fatalf("unauthorized menu = %q, %q", entries[0].Title, entries[1].Title)
	}
	if !entries[0].Disabled {
		t.Fatal("the notice is not disabled")
	}
}

func TestWelcomeTextsInLanguage(t *testing.T) {
	withDisplayLanguage(t, "de")
	texts := localizedWelcomeTexts()
	if texts.heading != "Willkommen bei Rectangle!" {
		t.Fatalf("heading = %q", texts.heading)
	}
	if texts.spectacle != "Spectacle" {
		t.Fatalf("Spectacle button = %q", texts.spectacle)
	}

	withDisplayLanguage(t, "")
	if english := localizedWelcomeTexts(); english.recommended != "Recommended" || english.subtitle != "Please select your default shortcuts and behavior" {
		t.Fatalf("English welcome texts = %+v", english)
	}
}

func TestSizeWarningTitleInLanguage(t *testing.T) {
	withDisplayLanguage(t, "pt-BR")
	if got := localize("Minimum window size reached"); got != "Tamanho mínimo da janela atingido" {
		t.Fatalf("size warning title = %q", got)
	}
}

func TestURLTaskAlertText(t *testing.T) {
	title, message, allow, cancel := urlTaskAlertText("tile", "com.example.App")
	if title != "Allow Rectangle URL action?" || allow != "Allow" || cancel != "Cancel" ||
		message != `An external source asked Rectangle to perform "tile" on app bundle id "com.example.App". Allow?` {
		t.Fatalf("English alert = %q %q %q %q", title, message, allow, cancel)
	}
	withDisplayLanguage(t, "es")
	title, message, _, _ = urlTaskAlertText("tile", "com.example.App")
	if title == "Allow Rectangle URL action?" || !strings.Contains(message, "tile") || !strings.Contains(message, "com.example.App") || strings.Contains(message, "%") {
		t.Fatalf("Spanish alert = %q %q", title, message)
	}
}

func TestFormatObjectArgumentsPositions(t *testing.T) {
	if got := formatObjectArguments("%2$@ then %1$@", "a", "b"); got != "b then a" {
		t.Fatalf("positional = %q", got)
	}
	if got := formatObjectArguments("%@ %@ %@", "a", "b"); got != "a b " {
		t.Fatalf("missing = %q", got)
	}
}

func TestDesktopLanguagesOverride(t *testing.T) {
	if got := desktopLanguages(" de-AT, en ,"); !reflect.DeepEqual(got, []string{"de-AT", "en"}) {
		t.Fatalf("override = %q", got)
	}
	if got := resolveLanguage(desktopLanguages("de-AT,en")); got != "de" {
		t.Fatalf("de-AT resolves to %q", got)
	}
}
