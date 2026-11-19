package main

// localizationKeys are the fixed English strings of the desktop UI that are localized
// with localize. Each is also its upstream String Catalog key. The window-action
// displays and categories are not listed here: scripts/gen_localizations.py reads
// them from menu_actions.go. The generator reads this list from its literals, so keep
// one string per line. Launch at Login and the rectanglego name are not listed: the
// catalog has no entry for them, so they stay English.
var localizationKeys = []string{
	"Ignore frontmost.app",
	"Use frontmost.app as Todo App",
	"Use as Todo Window",
	"Enable Todo Mode",
	"Reflow Todo",
	"Quit Rectangle",
	"Not Authorized to Control Your Computer",
	"Authorize…",
	"Minimum window size reached",
	"Welcome to Rectangle!",
	"Please select your default shortcuts and behavior",
	"Recommended",
	"Spectacle",
	"Spectacle shortcuts are more likely to conflict with other shortcuts",
	"Choosing Spectacle will also cycle 1/2, 2/3, and 1/3 window widths on repeated shortcuts",
}
