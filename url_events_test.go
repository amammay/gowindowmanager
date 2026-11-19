package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// fakeURLSource is a queue of URL events with a scripted confirmation answer.
type fakeURLSource struct {
	queue         []urlEvent
	confirmAnswer bool
	confirms      [][2]string
}

func (f *fakeURLSource) Take() (urlEvent, bool) {
	if len(f.queue) == 0 {
		return urlEvent{}, false
	}
	ev := f.queue[0]
	f.queue = f.queue[1:]
	return ev, true
}

func (f *fakeURLSource) Confirm(action, bundleID string) bool {
	f.confirms = append(f.confirms, [2]string{action, bundleID})
	return f.confirmAnswer
}

// fakeURLSession records the actions that the URL handler runs.
type fakeURLSession struct {
	performed []string
	err       error
}

func (f *fakeURLSession) PerformURL(action string) error {
	f.performed = append(f.performed, action)
	return f.err
}

// urlHarness wires a urlController to fakes and records the settings writes and
// reloads, and the log lines.
type urlHarness struct {
	source   *fakeURLSource
	session  *fakeURLSession
	writes   int
	reloads  int
	logs     []string
	reloadOK error
	ctrl     *urlController
}

func newURLHarness(t *testing.T, configPath string) *urlHarness {
	t.Helper()
	h := &urlHarness{source: &fakeURLSource{}, session: &fakeURLSession{}}
	h.ctrl = &urlController{
		source:     h.source,
		session:    h.session,
		configPath: configPath,
		write: func(path string, s SettingsSnapshot) error {
			h.writes++
			return WriteSettingsFile(path, s)
		},
		reload: func() error {
			h.reloads++
			return h.reloadOK
		},
		logf: func(format string, args ...any) {
			h.logs = append(h.logs, fmt.Sprintf(format, args...))
		},
	}
	return h
}

func taskEvent(rawURL string, self bool, frontmost string, hasFrontmost bool) urlEvent {
	return urlEvent{URL: rawURL, SelfTriggered: self, FrontmostBundleID: frontmost, HasFrontmostBundleID: hasFrontmost}
}

func TestParseURLBothSchemesIdentical(t *testing.T) {
	pairs := []struct{ a, b string }{
		{"rectangle://execute-action?name=left-half", "rectanglego://execute-action?name=left-half"},
		{"RECTANGLE://EXECUTE-ACTION?name=max", "RECTANGLEGO://EXECUTE-ACTION?name=max"},
		{"rectangle://execute-action?name=display-1", "rectanglego://execute-action?name=display-1"},
		{"rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", "rectanglego://execute-task?name=ignore-app&app-bundle-id=com.example.App"},
		{"rectangle://execute-task?name=unignore-app", "rectanglego://execute-task?name=unignore-app"},
	}
	for _, p := range pairs {
		a, errA := ParseURL(p.a)
		b, errB := ParseURL(p.b)
		if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
			t.Fatalf("%q = %+v, %v; %q = %+v, %v", p.a, a, errA, p.b, b, errB)
		}
	}
	got, err := ParseActionURL("rectanglego://execute-action?name=max")
	if err != nil || got != "maximize" {
		t.Fatalf("ParseActionURL rectanglego: %q, %v", got, err)
	}
}

func TestParseURLRejectsOtherSchemesNamedLikeOurs(t *testing.T) {
	for _, raw := range []string{
		"rectanglegox://execute-action?name=left-half",
		"rectangle-go://execute-action?name=left-half",
		"rectangleg://execute-action?name=left-half",
		"https://rectanglego?name=left-half",
	} {
		if _, err := ParseURL(raw); err == nil || !strings.Contains(err.Error(), "scheme") {
			t.Fatalf("ParseURL(%q) = %v; want a scheme error", raw, err)
		}
	}
}

func TestURLControllerActionRunsThroughSession(t *testing.T) {
	h := newURLHarness(t, "")
	h.source.queue = []urlEvent{
		{URL: "rectangle://execute-action?name=max"},
		{URL: "rectanglego://execute-action?name=left-half"},
	}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"maximize", "left-half"}; !reflect.DeepEqual(h.session.performed, want) {
		t.Fatalf("performed %v; want %v", h.session.performed, want)
	}
	if len(h.source.confirms) != 0 || h.writes != 0 || h.reloads != 0 {
		t.Fatalf("an action URL must not confirm, write or reload: confirms=%v writes=%d reloads=%d", h.source.confirms, h.writes, h.reloads)
	}
}

func TestURLControllerActionErrorIsReturned(t *testing.T) {
	h := newURLHarness(t, "")
	h.session.err = errors.New("no window")
	h.source.queue = []urlEvent{{URL: "rectangle://execute-action?name=max"}}
	if err := h.ctrl.Poll(); err == nil || err.Error() != "no window" {
		t.Fatalf("Poll = %v; want the session error", err)
	}
}

func TestURLControllerInvalidURLIsLoggedAndIgnored(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	h := newURLHarness(t, path)
	h.source.queue = []urlEvent{
		{URL: "http://execute-action?name=left-half"},
		{URL: "rectangle://execute-action?name=no-such-action"},
		{URL: "rectangle://execute-task?name=toggle-app"},
		{URL: "rectangle://execute-action?name=left-half", Truncated: true},
		{URL: ""},
	}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(h.session.performed) != 0 || len(h.source.confirms) != 0 || h.writes != 0 || h.reloads != 0 {
		t.Fatalf("invalid URLs must change nothing: performed=%v confirms=%v writes=%d reloads=%d", h.session.performed, h.source.confirms, h.writes, h.reloads)
	}
	if len(h.logs) != 5 {
		t.Fatalf("logs = %q; want one line per invalid URL", h.logs)
	}
}

func TestURLControllerTaskNeedsConfig(t *testing.T) {
	h := newURLHarness(t, "")
	h.source.confirmAnswer = true
	h.source.queue = []urlEvent{taskEvent("rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", false, "", false)}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(h.source.confirms) != 0 || h.writes != 0 || h.reloads != 0 {
		t.Fatalf("a task without --config must not confirm or write: confirms=%v writes=%d", h.source.confirms, h.writes)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "--config") {
		t.Fatalf("logs = %q; want a --config message", h.logs)
	}
}

func TestURLControllerTaskDeclinedWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	h := newURLHarness(t, path)
	h.source.confirmAnswer = false
	h.source.queue = []urlEvent{taskEvent("rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.two", false, "", false)}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if want := [][2]string{{"ignore-app", "com.example.two"}}; !reflect.DeepEqual(h.source.confirms, want) {
		t.Fatalf("confirms = %v; want %v", h.source.confirms, want)
	}
	if h.writes != 0 || h.reloads != 0 {
		t.Fatalf("declined task wrote=%d reloaded=%d", h.writes, h.reloads)
	}
	if want := []string{"com.example.one"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestURLControllerTaskAcceptedWritesAndReloads(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	h := newURLHarness(t, path)
	h.source.confirmAnswer = true
	h.source.queue = []urlEvent{taskEvent("rectanglego://execute-task?name=ignore-app&app-bundle-id=com.example.two", false, "", false)}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if h.writes != 1 || h.reloads != 1 {
		t.Fatalf("writes=%d reloads=%d; want 1 and 1", h.writes, h.reloads)
	}
	if want := []string{"com.example.one", "com.example.two"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestURLControllerTaskUnchangedDoesNotReload(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	h := newURLHarness(t, path)
	h.source.confirmAnswer = true
	h.source.queue = []urlEvent{taskEvent("rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.one", false, "", false)}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if h.writes != 0 || h.reloads != 0 {
		t.Fatalf("an unchanged list wrote=%d reloaded=%d", h.writes, h.reloads)
	}
}

func TestURLControllerSelfTriggeredTaskSkipsConfirmation(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	h := newURLHarness(t, path)
	h.source.confirmAnswer = false
	h.source.queue = []urlEvent{taskEvent("rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", true, "io.github.amammay.rectanglego", true)}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(h.source.confirms) != 0 {
		t.Fatalf("a task from this app must not be confirmed: %v", h.source.confirms)
	}
	if h.writes != 1 || h.reloads != 1 {
		t.Fatalf("writes=%d reloads=%d; want 1 and 1", h.writes, h.reloads)
	}
	if want := []string{"com.example.App"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestURLControllerTaskDefaultsToFrontmostAtReceipt(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.frontmost"})
	h := newURLHarness(t, path)
	h.source.confirmAnswer = true
	h.source.queue = []urlEvent{
		taskEvent("rectangle://execute-task?name=unignore-app", false, "com.example.frontmost", true),
	}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if want := [][2]string{{"unignore-app", "com.example.frontmost"}}; !reflect.DeepEqual(h.source.confirms, want) {
		t.Fatalf("confirms = %v; want %v", h.source.confirms, want)
	}
	if len(disabledAppsOf(t, path)) != 0 {
		t.Fatalf("disabledApps = %v; want empty", disabledAppsOf(t, path))
	}
}

func TestURLControllerTaskWithoutFrontmostIsLogged(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	h := newURLHarness(t, path)
	h.source.confirmAnswer = true
	h.source.queue = []urlEvent{taskEvent("rectangle://execute-task?name=ignore-app", false, "", false)}
	if err := h.ctrl.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(h.source.confirms) != 0 || h.writes != 0 {
		t.Fatalf("an unidentified app must not confirm or write: confirms=%v writes=%d", h.source.confirms, h.writes)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "app-bundle-id") {
		t.Fatalf("logs = %q", h.logs)
	}
}

func TestURLControllerReloadFatalErrorPropagates(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	h := newURLHarness(t, path)
	h.source.confirmAnswer = true
	fatal := &fatalShortcutReloadError{errors.New("cannot restore")}
	h.reloadOK = fatal
	h.source.queue = []urlEvent{taskEvent("rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", true, "", false)}
	err := h.ctrl.Poll()
	var got *fatalShortcutReloadError
	if !errors.As(err, &got) {
		t.Fatalf("Poll = %v; want the fatal reload error", err)
	}
}

func TestURLControllerNilSourceIsInert(t *testing.T) {
	var c *urlController
	if err := c.Poll(); err != nil {
		t.Fatal(err)
	}
	if err := (&urlController{}).Poll(); err != nil {
		t.Fatal(err)
	}
}

func TestPerformURLKeepsPlacementHistory(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.PerformURL("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.PerformURL("restore"); err != nil {
		t.Fatalf("restore after a URL action: %v", err)
	}
	if a.frame != (Rect{10, 10, 20, 20}) {
		t.Fatalf("restore frame = %+v; want the original frame", a.frame)
	}
}

func TestURLSourceIsNotCooperative(t *testing.T) {
	if coopAllowsResize(coopSourceURL) {
		t.Fatal("a URL action must not resize neighbouring windows, as upstream's url source")
	}
}

// bundleTemplatePlist returns the Info.plist template that scripts/build_app.sh
// writes, between its PLIST heredoc markers.
func bundleTemplatePlist(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("scripts/build_app.sh")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case !in && strings.HasPrefix(line, "cat >\"$plist\" <<PLIST"):
			in = true
		case in && line == "PLIST":
			return b.String()
		case in:
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	t.Fatal("PLIST heredoc not found in scripts/build_app.sh")
	return ""
}

// plistNode is a minimal XML element tree for checking the plist template.
type plistNode struct {
	name     string
	text     string
	children []*plistNode
}

func parsePlistTree(t *testing.T, doc string) *plistNode {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	root := &plistNode{}
	stack := []*plistNode{root}
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch v := tok.(type) {
		case xml.StartElement:
			n := &plistNode{name: v.Name.Local}
			top := stack[len(stack)-1]
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			stack[len(stack)-1].text += strings.TrimSpace(string(v))
		}
	}
	if len(stack) != 1 {
		t.Fatal("plist template is not well formed")
	}
	return root
}

func TestBundlePlistRegistersBothSchemes(t *testing.T) {
	plist := bundleTemplatePlist(t)
	// The template's shell variables are filled in by the build; they are not
	// inside the URL types, so the XML parses as it is.
	root := parsePlistTree(t, plist)
	dict := findPlistDict(t, root)
	var schemes []string
	for i := 0; i+1 < len(dict.children); i += 2 {
		if dict.children[i].text != "CFBundleURLTypes" {
			continue
		}
		arr := dict.children[i+1]
		if len(arr.children) != 1 || arr.children[0].name != "dict" {
			t.Fatalf("CFBundleURLTypes must hold one dict")
		}
		entry := arr.children[0]
		for j := 0; j+1 < len(entry.children); j += 2 {
			if entry.children[j].text != "CFBundleURLSchemes" {
				continue
			}
			for _, s := range entry.children[j+1].children {
				schemes = append(schemes, s.text)
			}
		}
	}
	if want := []string{"rectangle", "rectanglego"}; !reflect.DeepEqual(schemes, want) {
		t.Fatalf("URL schemes = %v; want %v", schemes, want)
	}
}

// findPlistDict returns the top-level dict of a plist document.
func findPlistDict(t *testing.T, root *plistNode) *plistNode {
	t.Helper()
	for _, c := range root.children {
		if c.name == "plist" {
			for _, d := range c.children {
				if d.name == "dict" {
					return d
				}
			}
		}
	}
	t.Fatal("no top-level dict in the plist template")
	return nil
}
