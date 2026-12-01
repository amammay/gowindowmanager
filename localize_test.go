package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/amammay/gowindowmanager/internal/localize"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withDisplayLanguage sets the desktop UI language for one test, and restores the
// English default afterwards.
func withDisplayLanguage(t *testing.T, language string) {
	t.Helper()
	previous := localize.Language()
	localize.SetLanguage(language)
	t.Cleanup(func() { localize.SetLanguage(previous) })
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
		t.Run(tc.language, func(t *testing.T) {
			got := [4]string{localize.TextIn(tc.language, "Todo Side Left"), localize.TextIn(tc.language, "Todo Side Right"), localize.TextIn(tc.language, "Left"), localize.TextIn(tc.language, "Right")}
			{
				want := [4]string{tc.left, tc.right, tc.leftHalf, tc.rightHalf}
				assert.Equalf(t, want, got, "%q: Todo side and half names = %q; want %q", tc.language, got, want)
			}
		})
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
		assert.Equalf(t, want, titles, "%q: Todo side options = %q; want %q", language, titles, want)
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
			assert.Failf(t, "test failure", "tag %d title = %q; want %q", tag, titles[tag], title)
		}
	}
	{
		got := unauthorizedMenuEntries()[0].Title
		assert.Equalf(t, string("Not Authorized to Control Your Computer"), got, "unauthorized notice = %q", got)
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
			assert.Failf(t, "test failure", "tag %d title = %q; want %q", tag, titles[tag], title)
		}
	}
	// The brand word in Quit is this CLI's name, and Launch at Login stays English
	// because the catalog has no entry for it.
	if titles[menuTagLaunchAtLogin] != "Launch at Login" {
		assert.Failf(t, "test failure", "Launch at Login = %q", titles[menuTagLaunchAtLogin])
	}
	assert.Truef(t, slices.Contains(windowTitles, "Zentrieren"), "window actions in German do not include Zentrieren: %q", windowTitles)
}

func TestUnauthorizedMenuInJapanese(t *testing.T) {
	withDisplayLanguage(t, "ja")
	entries := unauthorizedMenuEntries()
	if entries[0].Title != "コンピューターを制御する権限がありません" || entries[1].Title != "許可…" {
		require.FailNowf(t, "test failure", "unauthorized menu = %q, %q", entries[0].Title, entries[1].Title)
	}
	require.True(t, entries[0].Disabled, "the notice is not disabled")
}

func TestWelcomeTextsInLanguage(t *testing.T) {
	withDisplayLanguage(t, "de")
	texts := localizedWelcomeTexts()
	require.Equalf(t, string("Willkommen bei Rectangle!"), texts.heading, "heading = %q", texts.heading)
	require.Equalf(t, string("Spectacle"), texts.spectacle, "Spectacle button = %q", texts.spectacle)

	withDisplayLanguage(t, "")
	{
		english := localizedWelcomeTexts()
		require.Falsef(t, english.recommended != "Recommended" || english.subtitle != "Please select your default shortcuts and behavior", "English welcome texts = %+v", english)
	}
}

func TestSizeWarningTitleInLanguage(t *testing.T) {
	withDisplayLanguage(t, "pt-BR")
	{
		got := localize.Text("Minimum window size reached")
		require.Equalf(t, string("Tamanho mínimo da janela atingido"), got, "size warning title = %q", got)
	}
}

func TestURLTaskAlertText(t *testing.T) {
	title, message, allow, cancel := urlTaskAlertText("tile", "com.example.App")
	require.Falsef(t, title != "Allow Rectangle URL action?" || allow != "Allow" || cancel != "Cancel" ||
		message != `An external source asked Rectangle to perform "tile" on app bundle id "com.example.App". Allow?`, "English alert = %q %q %q %q", title, message, allow, cancel)
	withDisplayLanguage(t, "es")
	title, message, _, _ = urlTaskAlertText("tile", "com.example.App")
	require.Falsef(t, title == "Allow Rectangle URL action?" || !strings.Contains(message, "tile") || !strings.Contains(message, "com.example.App") || strings.Contains(message, "%"), "Spanish alert = %q %q", title, message)
}

func TestDesktopLanguagesOverride(t *testing.T) {
	{
		got := desktopLanguages(" de-AT, en ,")
		require.Equalf(t, []string{"de-AT", "en"}, got, "override = %q", got)
	}
	{
		previous := localize.Language()
		t.Cleanup(func() { localize.SetLanguage(previous) })
		localize.SetPreferredLanguages(desktopLanguages("de-AT,en"))
		got := localize.Language()
		require.Equalf(t, "de", got, "de-AT resolves to %q", got)
	}
}
