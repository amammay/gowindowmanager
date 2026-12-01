package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMouseButtonNamesFollowUpstreamNumbering(t *testing.T) {
	for button, want := range map[int]string{2: "MiddleButton", 3: "Button4", 4: "Button5", 31: "Button32"} {
		got, ok := mouseButtonName(button)
		assert.Falsef(t, !ok || got != want, "mouseButtonName(%d) = %q, %v; want %q", button, got, ok, want)
	}
	for _, button := range []int{-1, 0, 1, 32} {
		{
			name, ok := mouseButtonName(button)
			assert.Falsef(t, ok, "mouseButtonName(%d) = %q; want no name", button, name)
		}
	}
}

func TestMouseButtonNumberParsing(t *testing.T) {
	valid := map[string]int{"MiddleButton": 2, "middlebutton": 2, "Button4": 3, "button4": 3, " Button32 ": 31}
	for name, want := range valid {
		got, ok := mouseButtonNumber(name)
		assert.Falsef(t, !ok || got != want, "mouseButtonNumber(%q) = %d, %v; want %d", name, got, ok, want)
	}
	// Button1 and Button2 are the left and right buttons, and Button3 would be the
	// middle one, which has its own name. None of them can be a shortcut.
	invalid := []string{"Button1", "Button2", "Button3", "Button33", "Button04", "Button 4", "Button", "Button-4", "Button+4", "ButtonX", "Middle", "MiddleButton2", "Left", "Right", "Button99999999999999999999"}
	for _, name := range invalid {
		{
			got, ok := mouseButtonNumber(name)
			assert.Falsef(t, ok, "mouseButtonNumber(%q) = %d; want rejection", name, got)
		}
	}
}

func TestMouseButtonKeyCodesMatchRectangle(t *testing.T) {
	{
		code, ok := mouseButtonKeyCode("MiddleButton")
		require.Falsef(t, !ok || code != 0xFFC2, "MiddleButton code = %#x, %v; want 0xFFC2", code, ok)
	}
	{
		code, ok := mouseButtonKeyCode("Button4")
		require.Falsef(t, !ok || code != 0xFFC3, "Button4 code = %#x, %v; want 0xFFC3", code, ok)
	}
	for button := 2; button <= 31; button++ {
		name, _ := mouseButtonName(button)
		code, ok := mouseButtonKeyCode(name)
		require.Truef(t, ok, "%s has no code", name)
		back, ok := mouseButtonForKeyCode(int64(code))
		require.Falsef(t, !ok || back != name, "code %#x maps back to %q, %v; want %q", code, back, ok, name)
	}
	// Codes outside the mouse range, including the left and right buttons, have no name.
	for _, code := range []int64{0xFFC0, 0xFFC1, 0xFFE0, 0xFFC0 + 32, 0x7B, 0xFFFF} {
		{
			name, ok := mouseButtonForKeyCode(code)
			assert.Falsef(t, ok, "code %#x = %q; want no mouse button", code, name)
		}
	}
	{
		name, ok := rectangleKeyName(0xFFC0 + 3)
		assert.Falsef(t, !ok || name != "Button4", "rectangleKeyName(0xFFC3) = %q, %v; want Button4", name, ok)
	}
}

func TestMouseButtonShortcutValidation(t *testing.T) {
	validated, err := validateShortcuts([]Shortcut{
		{Key: "button4", Action: "left-half"},
		{Key: "MiddleButton", Modifiers: []string{"Option"}, Action: "right-half"},
	})
	require.NoError(t, err)
	if validated[0].Key != "Button4" || len(validated[0].Modifiers) != 0 {
		require.FailNowf(t, "test failure", "bare Button4 normalized to %+v", validated[0])
	}
	if validated[1].Key != "MiddleButton" || validated[1].Modifiers[0] != "Option" {
		require.FailNowf(t, "test failure", "MiddleButton+Option normalized to %+v", validated[1])
	}
	for _, key := range []string{"Button1", "Button2", "Button3", "Button33"} {
		{
			_, err := validateShortcuts([]Shortcut{{Key: key, Action: "left-half"}})
			assert.Errorf(t, err, "validateShortcuts accepted %s", key)
		}
	}
}

func TestMouseButtonModifierPolicyMirrorsUpstream(t *testing.T) {
	// Upstream's recorder takes a bare button press, but a key needs a modifier
	// unless allowAnyShortcut is set.
	mouse := DefaultSettings()
	mouse.Shortcuts = []Shortcut{{Key: "Button4", Action: "left-half"}}
	{
		_, err := validateSettings(mouse)
		require.NoErrorf(t, err, "bare mouse shortcut rejected without allowAnyShortcut: %v", err)
	}
	keyboard := DefaultSettings()
	keyboard.Shortcuts = []Shortcut{{Key: "A", Action: "left-half"}}
	{
		_, err := validateSettings(keyboard)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "modifier"), "bare key shortcut accepted without allowAnyShortcut: %v", err)
	}
}

func TestMouseButtonDuplicatesFollowKeyRules(t *testing.T) {
	cases := []struct {
		name string
		in   []Shortcut
		bad  bool
	}{
		{"same button and modifiers", []Shortcut{
			{Key: "MiddleButton", Modifiers: []string{"Option"}, Action: "left-half"},
			{Key: "MiddleButton", Modifiers: []string{"Option"}, Action: "right-half"},
		}, true},
		{"same button, modifiers in another order", []Shortcut{
			{Key: "Button4", Modifiers: []string{"Command", "Shift"}, Action: "left-half"},
			{Key: "Button4", Modifiers: []string{"Shift", "Command"}, Action: "right-half"},
		}, true},
		{"same button, different modifiers", []Shortcut{
			{Key: "Button4", Modifiers: []string{"Option"}, Action: "left-half"},
			{Key: "Button4", Modifiers: []string{"Control"}, Action: "right-half"},
		}, false},
		{"bare button and modified button", []Shortcut{
			{Key: "Button4", Action: "left-half"},
			{Key: "Button4", Modifiers: []string{"Option"}, Action: "right-half"},
		}, false},
		{"mouse and key with the same modifiers", []Shortcut{
			{Key: "MiddleButton", Modifiers: []string{"Option"}, Action: "left-half"},
			{Key: "A", Modifiers: []string{"Option"}, Action: "right-half"},
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := validateShortcuts(c.in)
			assert.Equalf(t, c.bad, err != nil, "%s: err = %v; want duplicate=%v", c.name, err, c.bad)
		})
	}
}

func TestMouseButtonsCountTowardTheCap(t *testing.T) {
	// The 30 valid buttons, bare, then the first two again with Option, make 32 distinct chords.
	var full []Shortcut
	for i := 0; i < 32; i++ {
		name, ok := mouseButtonName(2 + i%30)
		require.True(t, ok, "no name for a valid button")
		s := Shortcut{Key: name, Action: "left-half"}
		if i >= 30 {
			s.Modifiers = []string{"Option"}
		}
		full = append(full, s)
	}
	{
		_, err := validateShortcuts(full[:31])
		require.NoErrorf(t, err, "31 entries rejected: %v", err)
	}
	{
		_, err := validateShortcuts(full)
		require.NoErrorf(t, err, "32 mouse entries rejected: %v", err)
	}
	{
		_, err := validateShortcuts(append(full, Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}))
		require.Error(t, err, "33 entries accepted; the cap counts mouse shortcuts too")
	}
}

func TestSplitMouseButtonShortcuts(t *testing.T) {
	set := []Shortcut{
		{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"},
		{Key: "Button4", Action: "right-half"},
		{Key: "MiddleButton", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}},
	}
	keyboard, mouse := splitMouseButtonShortcuts(set)
	require.Falsef(t, len(keyboard) != 1 || keyboard[0].Key != "A", "keyboard = %+v", keyboard)
	require.Falsef(t, len(mouse) != 2 || mouse[0].Key != "Button4" || mouse[1].Key != "MiddleButton", "mouse = %+v", mouse)
}

func TestRectangleImportsMouseButtonKeyCodes(t *testing.T) {
	// 65475 is 0xFFC3 (Button4), 65474 is 0xFFC2 (MiddleButton), 65478 is 0xFFC6 (Button7),
	// and 65472 is 0xFFC0, the left button, which has no shortcut name.
	objects := map[string]json.RawMessage{
		"leftHalf":  json.RawMessage(`{"keyCode":65475,"modifierFlags":0}`),
		"rightHalf": json.RawMessage(`{"keyCode":65478,"modifierFlags":524288}`),
		"maximize":  json.RawMessage(`{"keyCode":65474,"modifierFlags":0}`),
		"center":    json.RawMessage(`{"keyCode":65472,"modifierFlags":0}`),
	}
	doc := map[string]json.RawMessage{}
	notes := importRectangleShortcuts(objects, doc, false)
	var got []Shortcut
	if err := json.Unmarshal(doc["shortcuts"], &got); err != nil {
		require.FailNowf(t, "test failure", "shortcuts = %s: %v", doc["shortcuts"], err)
	}
	byAction := map[string]Shortcut{}
	for _, s := range got {
		byAction[s.Action] = s
	}
	{
		s := byAction["left-half"]
		assert.Falsef(t, s.Key != "Button4" || len(s.Modifiers) != 0, "keyCode 65475 imported as %+v; want bare Button4", s)
	}
	{
		s := byAction["right-half"]
		assert.Falsef(t, s.Key != "Button7" || len(s.Modifiers) != 1 || s.Modifiers[0] != "Option", "keyCode 65478 with Option imported as %+v; want Option+Button7", s)
	}
	{
		s := byAction["maximize"]
		assert.Falsef(t, s.Key != "MiddleButton" || len(s.Modifiers) != 0, "keyCode 65474 imported as %+v; want bare MiddleButton", s)
	}
	{
		_, ok := byAction["center"]
		assert.Falsef(t, ok, "left-button keyCode 65472 imported; want it skipped")
	}
	var reported bool
	for _, n := range notes {
		if n.Key == "shortcuts.center" && strings.Contains(n.Message, "no key name") {
			reported = true
		}
	}
	assert.Truef(t, reported, "left-button keyCode not reported in notes: %+v", notes)
}

func TestRectangleExportsAndReimportsMouseButtons(t *testing.T) {
	in := []Shortcut{
		{Key: "Button4", Modifiers: []string{"Option"}, Action: "left-half"},
		{Key: "MiddleButton", Action: "right-half"},
	}
	exported, notes := exportRectangleShortcuts(in)
	require.Emptyf(t, notes, "notes = %+v", notes)
	button4, ok := exported["leftHalf"].(map[string]any)
	if !ok || button4["keyCode"] != 0xFFC3 || button4["modifierFlags"] != uint64(1<<19) {
		require.FailNowf(t, "test failure", "Button4 exported as %+v", exported["leftHalf"])
	}
	middle, ok := exported["rightHalf"].(map[string]any)
	if !ok || middle["keyCode"] != 0xFFC2 || middle["modifierFlags"] != uint64(0) {
		require.FailNowf(t, "test failure", "MiddleButton exported as %+v", exported["rightHalf"])
	}
	// The export is read back through the importer, and the chords survive.
	objects := map[string]json.RawMessage{}
	for upstream, v := range exported {
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		objects[upstream] = raw
	}
	doc := map[string]json.RawMessage{}
	importRectangleShortcuts(objects, doc, false)
	var back []Shortcut
	noErr(t, json.Unmarshal(doc["shortcuts"], &back))
	require.Lenf(t, back, 2, "reimported %d shortcuts; want 2: %+v", len(back), back)
	byAction := map[string]Shortcut{}
	for _, s := range back {
		byAction[s.Action] = s
	}
	{
		s := byAction["left-half"]
		assert.Falsef(t, s.Key != "Button4" || len(s.Modifiers) != 1 || s.Modifiers[0] != "Option", "Button4 round trip = %+v", s)
	}
	{
		s := byAction["right-half"]
		assert.Falsef(t, s.Key != "MiddleButton" || len(s.Modifiers) != 0, "MiddleButton round trip = %+v", s)
	}
}

func TestMouseButtonShortcutsHaveNoMenuKeyEquivalent(t *testing.T) {
	keys := windowActionKeyEquivalents([]Shortcut{
		{Key: "Button4", Modifiers: []string{"Option"}, Action: "left-half"},
		{Key: "MiddleButton", Action: "right-half"},
		{Key: "A", Modifiers: []string{"Option"}, Action: "maximize"},
	})
	{
		_, ok := keys["left-half"]
		assert.False(t, ok, "a Button4 shortcut produced a menu key equivalent")
	}
	{
		_, ok := keys["right-half"]
		assert.False(t, ok, "a MiddleButton shortcut produced a menu key equivalent")
	}
	{
		k, ok := keys["maximize"]
		assert.False(t, !ok || k.key == "", "a keyboard shortcut lost its menu key equivalent")
	}
}

// mouseRouteCase is one event of a router case, with the decision and index it must
// produce. The same table drives the Go router here and the C copy in the darwin test.
type mouseRouteCase struct {
	name   string
	event  mouseButtonEvent
	button int
	mods   uint32
	want   mouseButtonDecision
	index  int
}

var mouseRouteBindings = []mouseButtonBinding{
	{Button: 2, Mods: 0},
	{Button: 3, Mods: carbonModifierMask([]string{"Option"})},
	{Button: 3, Mods: carbonModifierMask([]string{"Command", "Shift"})},
}

// mouseRouteSequence is run in order against one router, so the held state carries across cases.
var mouseRouteSequence = []mouseRouteCase{
	{"bound bare middle press triggers", mouseButtonDown, 2, 0, mouseButtonTrigger, 0},
	{"its drag is swallowed", mouseButtonDragged, 2, 0, mouseButtonSwallow, -1},
	{"its release is swallowed", mouseButtonUp, 2, 0, mouseButtonSwallow, -1},
	{"release after release passes", mouseButtonUp, 2, 0, mouseButtonPass, -1},
	{"drag of an unheld button passes", mouseButtonDragged, 2, 0, mouseButtonPass, -1},
	{"modifier mismatch passes", mouseButtonDown, 3, 0, mouseButtonPass, -1},
	{"modifier match triggers", mouseButtonDown, 3, carbonModifierMask([]string{"Option"}), mouseButtonTrigger, 1},
	{"extra modifier flags do not match", mouseButtonDown, 3, carbonModifierMask([]string{"Option", "Shift"}), mouseButtonPass, -1},
	{"second binding of the same button", mouseButtonDown, 3, carbonModifierMask([]string{"Shift", "Command"}), mouseButtonTrigger, 2},
	{"a second press of a held button drops the old mark and triggers again", mouseButtonDown, 3, carbonModifierMask([]string{"Option"}), mouseButtonTrigger, 1},
	{"release of that press", mouseButtonUp, 3, 0, mouseButtonSwallow, -1},
	{"left button passes", mouseButtonDown, 0, 0, mouseButtonPass, -1},
	{"right button passes", mouseButtonDown, 1, 0, mouseButtonPass, -1},
	{"button 32 is out of range", mouseButtonDown, 32, 0, mouseButtonPass, -1},
	{"unbound button passes", mouseButtonDown, 5, 0, mouseButtonPass, -1},
	{"dragging an unheld button in range passes", mouseButtonDragged, 4, 0, mouseButtonPass, -1},
}

func TestMouseButtonRouterSemantics(t *testing.T) {
	var r mouseButtonRouter
	for _, c := range mouseRouteSequence {
		got, index := r.Route(c.event, c.button, c.mods, mouseRouteBindings)
		assert.Falsef(t, got != c.want || index != c.index, "%s: got (%d, %d); want (%d, %d)", c.name, got, index, c.want, c.index)
	}
	assert.Equalf(t, uint32(0), r.held, "held = %#x after a complete sequence; want none", r.held)
}

func TestMouseButtonRouterDropsHeldWithoutBindings(t *testing.T) {
	// A press that triggered and then loses its binding still swallows its release,
	// as upstream's router keeps the held mark until the release.
	var r mouseButtonRouter
	{
		got, _ := r.Route(mouseButtonDown, 2, 0, mouseRouteBindings)
		require.Equalf(t, mouseButtonDecision(mouseButtonTrigger), got, "trigger = %d", got)
	}
	{
		got, _ := r.Route(mouseButtonUp, 2, 0, nil)
		require.Equalf(t, mouseButtonDecision(mouseButtonSwallow), got, "release after unbinding = %d; want swallow", got)
	}
}

func TestMouseButtonBindingFor(t *testing.T) {
	b, ok := mouseButtonBindingFor(Shortcut{Key: "Button4", Modifiers: []string{"Control", "Command"}, Action: "left-half"})
	require.Falsef(t, !ok || b.Button != 3 || b.Mods != carbonModifierMask([]string{"Control", "Command"}), "binding = %+v, %v", b, ok)
	{
		_, ok := mouseButtonBindingFor(Shortcut{Key: "A", Action: "left-half"})
		require.False(t, ok, "a keyboard shortcut produced a mouse binding")
	}
}
