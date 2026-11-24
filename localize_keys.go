package main

// localizationKeys are the fixed English strings of the desktop UI that are localized
// with localize. Each is also its upstream String Catalog key. The window-action
// displays and categories are not listed here: scripts/gen_localizations.py reads
// them from menu_actions.go. The generator reads this list from its literals, so keep
// one string per line. The last group has no upstream catalog entry, so the generator
// reports each and it stays English until upstream adds one. The rectanglego name is
// not listed: it is not a UI string.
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
	"Settings…",
	"Snap Areas",
	"Behavior",
	"App Settings",
	"Launch on login",
	"Hide menu bar icon",
	"When the menu bar icon is hidden, relaunch Rectangle from Finder to open",
	"Repeated commands",
	"do nothing",
	"cycle through displays",
	"cycle sizes on side actions",
	"move to adjacent display on side actions",
	"move to adjacent display on side actions and cycle size at final edge",
	"cycle positions on quadrants, cycle sizes on side",
	"Switch to the opposite side on half actions",
	"Gaps between windows",
	"Snap windows by dragging",
	"Show *Extra* shortcuts in menu",
	"Default Shortcuts",
	"Cancel",
	"Allow Rectangle URL action?",
	"An external source asked Rectangle to perform \"%@\" on app bundle id \"%@\". Allow?",
	"Allow",
	"px",
	"Launch at Login",
	"Custom",
	"Replace",
	"Choosing a set replaces the shortcut list with its defaults.",
	"Your customized shortcuts will be replaced by the defaults of the chosen set.",
	"These settings can't be saved without a configuration file. Start listen with --config FILE to change them here.",
}
