package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMouseButtonNamesFollowUpstreamNumbering(t *testing.T) {
	for button, want := range map[int]string{2: "MiddleButton", 3: "Button4", 4: "Button5", 31: "Button32"} {
		got, ok := mouseButtonName(button)
		if !ok || got != want {
			t.Errorf("mouseButtonName(%d) = %q, %v; want %q", button, got, ok, want)
		}
	}
	for _, button := range []int{-1, 0, 1, 32} {
		if name, ok := mouseButtonName(button); ok {
			t.Errorf("mouseButtonName(%d) = %q; want no name", button, name)
		}
	}
}

func TestMouseButtonNumberParsing(t *testing.T) {
	valid := map[string]int{"MiddleButton": 2, "middlebutton": 2, "Button4": 3, "button4": 3, " Button32 ": 31}
	for name, want := range valid {
		got, ok := mouseButtonNumber(name)
		if !ok || got != want {
			t.Errorf("mouseButtonNumber(%q) = %d, %v; want %d", name, got, ok, want)
		}
	}
	// Button1 and Button2 are the left and right buttons, and Button3 would be the
	// middle one, which has its own name. None of them can be a shortcut.
	invalid := []string{"Button1", "Button2", "Button3", "Button33", "Button04", "Button 4", "Button", "Button-4", "Button+4", "ButtonX", "Middle", "MiddleButton2", "Left", "Right", "Button99999999999999999999"}
	for _, name := range invalid {
		if got, ok := mouseButtonNumber(name); ok {
			t.Errorf("mouseButtonNumber(%q) = %d; want rejection", name, got)
		}
	}
}

func TestMouseButtonKeyCodesMatchRectangle(t *testing.T) {
	if code, ok := mouseButtonKeyCode("MiddleButton"); !ok || code != 0xFFC2 {
		t.Fatalf("MiddleButton code = %#x, %v; want 0xFFC2", code, ok)
	}
	if code, ok := mouseButtonKeyCode("Button4"); !ok || code != 0xFFC3 {
		t.Fatalf("Button4 code = %#x, %v; want 0xFFC3", code, ok)
	}
	for button := 2; button <= 31; button++ {
		name, _ := mouseButtonName(button)
		code, ok := mouseButtonKeyCode(name)
		if !ok {
			t.Fatalf("%s has no code", name)
		}
		back, ok := mouseButtonForKeyCode(int64(code))
		if !ok || back != name {
			t.Fatalf("code %#x maps back to %q, %v; want %q", code, back, ok, name)
		}
	}
	// Codes outside the mouse range, including the left and right buttons, have no name.
	for _, code := range []int64{0xFFC0, 0xFFC1, 0xFFE0, 0xFFC0 + 32, 0x7B, 0xFFFF} {
		if name, ok := mouseButtonForKeyCode(code); ok {
			t.Errorf("code %#x = %q; want no mouse button", code, name)
		}
	}
	if name, ok := rectangleKeyName(0xFFC0 + 3); !ok || name != "Button4" {
		t.Errorf("rectangleKeyName(0xFFC3) = %q, %v; want Button4", name, ok)
	}
}

func TestMouseButtonShortcutValidation(t *testing.T) {
	validated, err := validateShortcuts([]Shortcut{
		{Key: "button4", Action: "left-half"},
		{Key: "MiddleButton", Modifiers: []string{"Option"}, Action: "right-half"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if validated[0].Key != "Button4" || len(validated[0].Modifiers) != 0 {
		t.Fatalf("bare Button4 normalized to %+v", validated[0])
	}
	if validated[1].Key != "MiddleButton" || validated[1].Modifiers[0] != "Option" {
		t.Fatalf("MiddleButton+Option normalized to %+v", validated[1])
	}
	for _, key := range []string{"Button1", "Button2", "Button3", "Button33"} {
		if _, err := validateShortcuts([]Shortcut{{Key: key, Action: "left-half"}}); err == nil {
			t.Errorf("validateShortcuts accepted %s", key)
		}
	}
}

func TestMouseButtonModifierPolicyMirrorsUpstream(t *testing.T) {
	// Upstream's recorder takes a bare button press, but a key needs a modifier
	// unless allowAnyShortcut is set.
	mouse := DefaultSettings()
	mouse.Shortcuts = []Shortcut{{Key: "Button4", Action: "left-half"}}
	if _, err := validateSettings(mouse); err != nil {
		t.Fatalf("bare mouse shortcut rejected without allowAnyShortcut: %v", err)
	}
	keyboard := DefaultSettings()
	keyboard.Shortcuts = []Shortcut{{Key: "A", Action: "left-half"}}
	if _, err := validateSettings(keyboard); err == nil || !strings.Contains(err.Error(), "modifier") {
		t.Fatalf("bare key shortcut accepted without allowAnyShortcut: %v", err)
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
		_, err := validateShortcuts(c.in)
		if (err != nil) != c.bad {
			t.Errorf("%s: err = %v; want duplicate=%v", c.name, err, c.bad)
		}
	}
}

func TestMouseButtonsCountTowardTheCap(t *testing.T) {
	// The 30 valid buttons, bare, then the first two again with Option, make 32 distinct chords.
	var full []Shortcut
	for i := 0; i < 32; i++ {
		name, ok := mouseButtonName(2 + i%30)
		if !ok {
			t.Fatal("no name for a valid button")
		}
		s := Shortcut{Key: name, Action: "left-half"}
		if i >= 30 {
			s.Modifiers = []string{"Option"}
		}
		full = append(full, s)
	}
	if _, err := validateShortcuts(full[:31]); err != nil {
		t.Fatalf("31 entries rejected: %v", err)
	}
	if _, err := validateShortcuts(full); err != nil {
		t.Fatalf("32 mouse entries rejected: %v", err)
	}
	if _, err := validateShortcuts(append(full, Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"})); err == nil {
		t.Fatal("33 entries accepted; the cap counts mouse shortcuts too")
	}
}

func TestSplitMouseButtonShortcuts(t *testing.T) {
	set := []Shortcut{
		{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"},
		{Key: "Button4", Action: "right-half"},
		{Key: "MiddleButton", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}},
	}
	keyboard, mouse := splitMouseButtonShortcuts(set)
	if len(keyboard) != 1 || keyboard[0].Key != "A" {
		t.Fatalf("keyboard = %+v", keyboard)
	}
	if len(mouse) != 2 || mouse[0].Key != "Button4" || mouse[1].Key != "MiddleButton" {
		t.Fatalf("mouse = %+v", mouse)
	}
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
		t.Fatalf("shortcuts = %s: %v", doc["shortcuts"], err)
	}
	byAction := map[string]Shortcut{}
	for _, s := range got {
		byAction[s.Action] = s
	}
	if s := byAction["left-half"]; s.Key != "Button4" || len(s.Modifiers) != 0 {
		t.Errorf("keyCode 65475 imported as %+v; want bare Button4", s)
	}
	if s := byAction["right-half"]; s.Key != "Button7" || len(s.Modifiers) != 1 || s.Modifiers[0] != "Option" {
		t.Errorf("keyCode 65478 with Option imported as %+v; want Option+Button7", s)
	}
	if s := byAction["maximize"]; s.Key != "MiddleButton" || len(s.Modifiers) != 0 {
		t.Errorf("keyCode 65474 imported as %+v; want bare MiddleButton", s)
	}
	if _, ok := byAction["center"]; ok {
		t.Errorf("left-button keyCode 65472 imported; want it skipped")
	}
	var reported bool
	for _, n := range notes {
		if n.Key == "shortcuts.center" && strings.Contains(n.Message, "no key name") {
			reported = true
		}
	}
	if !reported {
		t.Errorf("left-button keyCode not reported in notes: %+v", notes)
	}
}

func TestRectangleExportsAndReimportsMouseButtons(t *testing.T) {
	in := []Shortcut{
		{Key: "Button4", Modifiers: []string{"Option"}, Action: "left-half"},
		{Key: "MiddleButton", Action: "right-half"},
	}
	exported, notes := exportRectangleShortcuts(in)
	if len(notes) != 0 {
		t.Fatalf("notes = %+v", notes)
	}
	button4, ok := exported["leftHalf"].(map[string]any)
	if !ok || button4["keyCode"] != 0xFFC3 || button4["modifierFlags"] != uint64(1<<19) {
		t.Fatalf("Button4 exported as %+v", exported["leftHalf"])
	}
	middle, ok := exported["rightHalf"].(map[string]any)
	if !ok || middle["keyCode"] != 0xFFC2 || middle["modifierFlags"] != uint64(0) {
		t.Fatalf("MiddleButton exported as %+v", exported["rightHalf"])
	}
	// The export is read back through the importer, and the chords survive.
	objects := map[string]json.RawMessage{}
	for upstream, v := range exported {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		objects[upstream] = raw
	}
	doc := map[string]json.RawMessage{}
	importRectangleShortcuts(objects, doc, false)
	var back []Shortcut
	if err := json.Unmarshal(doc["shortcuts"], &back); err != nil {
		t.Fatal(err)
	}
	if len(back) != 2 {
		t.Fatalf("reimported %d shortcuts; want 2: %+v", len(back), back)
	}
	byAction := map[string]Shortcut{}
	for _, s := range back {
		byAction[s.Action] = s
	}
	if s := byAction["left-half"]; s.Key != "Button4" || len(s.Modifiers) != 1 || s.Modifiers[0] != "Option" {
		t.Errorf("Button4 round trip = %+v", s)
	}
	if s := byAction["right-half"]; s.Key != "MiddleButton" || len(s.Modifiers) != 0 {
		t.Errorf("MiddleButton round trip = %+v", s)
	}
}

func TestMouseButtonShortcutsHaveNoMenuKeyEquivalent(t *testing.T) {
	keys := windowActionKeyEquivalents([]Shortcut{
		{Key: "Button4", Modifiers: []string{"Option"}, Action: "left-half"},
		{Key: "MiddleButton", Action: "right-half"},
		{Key: "A", Modifiers: []string{"Option"}, Action: "maximize"},
	})
	if _, ok := keys["left-half"]; ok {
		t.Error("a Button4 shortcut produced a menu key equivalent")
	}
	if _, ok := keys["right-half"]; ok {
		t.Error("a MiddleButton shortcut produced a menu key equivalent")
	}
	if k, ok := keys["maximize"]; !ok || k.key == "" {
		t.Error("a keyboard shortcut lost its menu key equivalent")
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
		if got != c.want || index != c.index {
			t.Errorf("%s: got (%d, %d); want (%d, %d)", c.name, got, index, c.want, c.index)
		}
	}
	if r.held != 0 {
		t.Errorf("held = %#x after a complete sequence; want none", r.held)
	}
}

func TestMouseButtonRouterDropsHeldWithoutBindings(t *testing.T) {
	// A press that triggered and then loses its binding still swallows its release,
	// as upstream's router keeps the held mark until the release.
	var r mouseButtonRouter
	if got, _ := r.Route(mouseButtonDown, 2, 0, mouseRouteBindings); got != mouseButtonTrigger {
		t.Fatalf("trigger = %d", got)
	}
	if got, _ := r.Route(mouseButtonUp, 2, 0, nil); got != mouseButtonSwallow {
		t.Fatalf("release after unbinding = %d; want swallow", got)
	}
}

func TestMouseButtonBindingFor(t *testing.T) {
	b, ok := mouseButtonBindingFor(Shortcut{Key: "Button4", Modifiers: []string{"Control", "Command"}, Action: "left-half"})
	if !ok || b.Button != 3 || b.Mods != carbonModifierMask([]string{"Control", "Command"}) {
		t.Fatalf("binding = %+v, %v", b, ok)
	}
	if _, ok := mouseButtonBindingFor(Shortcut{Key: "A", Action: "left-half"}); ok {
		t.Fatal("a keyboard shortcut produced a mouse binding")
	}
}
