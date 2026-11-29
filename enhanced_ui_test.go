package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	testChrome   = "com.google.Chrome"
	testSafari   = "com.apple.Safari"
	testNoBundle = ""
)

func TestEnhancedUIModeValuesMatchUpstream(t *testing.T) {
	for want, got := range map[int]enhancedUIMode{1: enhancedUIDisableEnable, 2: enhancedUIDisableOnly, 3: enhancedUIFrontmostDisable, 4: enhancedUIAutomatic} {
		require.Equalf(t, want, int(got), "mode %d has value %d", want, got)
	}
}

func TestIsKnownChromiumBrowserMatchesFamilyPrefix(t *testing.T) {
	cases := map[string]bool{
		"com.google.Chrome":                true,
		"com.google.Chrome.canary":         true,
		"com.google.Chromey":               false,
		"com.google.ChromeX":               false,
		"org.chromium.Chromium":            true,
		"com.microsoft.edgemac":            true,
		"com.microsoft.edgemac.Beta":       true,
		"com.operasoftware.OperaGXNightly": true,
		"com.operasoftware.OperaGX.dev":    true,
		"company.thebrowser.dia":           true,
		"company.thebrowser.Browser":       true,
		"ai.perplexity.comet":              true,
		"com.openai.atlas":                 true,
		"com.openai.atlasx":                false,
		"com.apple.Safari":                 false,
		"":                                 false,
	}
	for bundleID, want := range cases {
		{
			got := isKnownChromiumBrowser(bundleID)
			require.Equalf(t, want, got, "isKnownChromiumBrowser(%q) = %v; want %v", bundleID, got, want)
		}
	}
}

// restoreTable is upstream restoresEnhancedUI for every mode, bundle and
// assistive state.
func TestRestoresEnhancedUIAcrossModes(t *testing.T) {
	for _, bundle := range []string{testChrome, testSafari, testNoBundle} {
		for _, assistive := range []bool{true, false} {
			want := map[enhancedUIMode]bool{
				enhancedUIDisableEnable:    true,
				enhancedUIDisableOnly:      false,
				enhancedUIFrontmostDisable: false,
				enhancedUIAutomatic:        assistive || !isKnownChromiumBrowser(bundle),
			}
			for mode, expect := range want {
				{
					got := mode.restoresEnhancedUI(bundle, assistive)
					require.Equalf(t, expect, got, "mode %d bundle %q assistive %v: restores = %v; want %v", mode, bundle, assistive, got, expect)
				}
			}
		}
	}
}

// disableTable is upstream disablesEnhancedUIOnApplicationActivation.
func TestDisablesEnhancedUIOnActivationAcrossModes(t *testing.T) {
	for _, bundle := range []string{testChrome, testSafari, testNoBundle} {
		for _, assistive := range []bool{true, false} {
			want := map[enhancedUIMode]bool{
				enhancedUIDisableEnable:    false,
				enhancedUIDisableOnly:      false,
				enhancedUIFrontmostDisable: true,
				enhancedUIAutomatic:        !assistive && isKnownChromiumBrowser(bundle),
			}
			for mode, expect := range want {
				{
					got := mode.disablesEnhancedUIOnActivation(bundle, assistive)
					require.Equalf(t, expect, got, "mode %d bundle %q assistive %v: disables = %v; want %v", mode, bundle, assistive, got, expect)
				}
			}
		}
	}
}

func TestUnknownEnhancedUIModeDoesNothing(t *testing.T) {
	m := enhancedUIMode(9)
	require.False(t, m.restoresEnhancedUI(testChrome, false) || m.disablesEnhancedUIOnActivation(testChrome, false), "unknown mode must neither restore nor disable")
}

// fakeEnhancedUI is one AXEnhancedUserInterface attribute with a log of writes.
type fakeEnhancedUI struct {
	value    bool
	readable bool
	writes   []bool
}

func (f *fakeEnhancedUI) read() (bool, bool) { return f.value, f.readable }
func (f *fakeEnhancedUI) write(enabled bool) {
	f.writes = append(f.writes, enabled)
	f.value = enabled
}

func TestBeginEnhancedUIAdjustmentSequence(t *testing.T) {
	cases := []struct {
		name       string
		mode       enhancedUIMode
		bundle     string
		assistive  bool
		value      bool
		readable   bool
		wantWrites []bool
	}{
		{"enabled, disableEnable restores", enhancedUIDisableEnable, testSafari, false, true, true, []bool{false, true}},
		{"enabled, disableOnly does not restore", enhancedUIDisableOnly, testSafari, false, true, true, []bool{false}},
		{"enabled, frontmostDisable does not restore", enhancedUIFrontmostDisable, testSafari, false, true, true, []bool{false}},
		{"enabled, automatic restores non-Chromium", enhancedUIAutomatic, testSafari, false, true, true, []bool{false, true}},
		{"enabled, automatic keeps Chromium off", enhancedUIAutomatic, testChrome, false, true, true, []bool{false}},
		{"enabled, automatic restores Chromium with assistive technology", enhancedUIAutomatic, testChrome, true, true, true, []bool{false, true}},
		{"disabled, disableEnable writes nothing", enhancedUIDisableEnable, testSafari, false, false, true, nil},
		{"unreadable (nil), disableEnable writes nothing", enhancedUIDisableEnable, testSafari, false, false, false, nil},
		{"unreadable with stale true still writes nothing", enhancedUIDisableEnable, testSafari, false, true, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeEnhancedUI{value: tc.value, readable: tc.readable}
			restore := beginEnhancedUIAdjustment(tc.mode, tc.bundle, tc.assistive, f.read, f.write)
			restore()
			if !reflect.DeepEqual(f.writes, tc.wantWrites) {
				require.FailNowf(t, "test failure", "writes = %v; want %v", f.writes, tc.wantWrites)
			}
		})
	}
}

func TestBeginEnhancedUIAdjustmentDisablesBeforeAdjustment(t *testing.T) {
	f := &fakeEnhancedUI{value: true, readable: true}
	restore := beginEnhancedUIAdjustment(enhancedUIDisableEnable, testSafari, false, f.read, f.write)
	if !reflect.DeepEqual(f.writes, []bool{false}) {
		require.FailNowf(t, "test failure", "writes before adjustment = %v; want [false]", f.writes)
	}
	restore()
	if !reflect.DeepEqual(f.writes, []bool{false, true}) {
		require.FailNowf(t, "test failure", "writes after restore = %v; want [false true]", f.writes)
	}
}

// fakeActivationNative scripts the frontmost application and records writes.
type fakeActivationNative struct {
	processID int
	bundleID  string
	ok        bool
	assistive bool
	writes    []int
	enabled   []bool
}

func (f *fakeActivationNative) FrontmostProcess() (int, string, bool) {
	return f.processID, f.bundleID, f.ok
}
func (f *fakeActivationNative) AssistiveTechnologyEnabled() bool { return f.assistive }
func (f *fakeActivationNative) SetEnhancedUI(processID int, enabled bool) error {
	f.writes = append(f.writes, processID)
	f.enabled = append(f.enabled, enabled)
	return nil
}

func newActivationUnderTest(native *fakeActivationNative, mode enhancedUIMode, clock *time.Time) *enhancedUIActivation {
	c := newEnhancedUIActivation(native, nil)
	c.mode = func() enhancedUIMode { return mode }
	c.now = func() time.Time { return *clock }
	return c
}

func TestEnhancedUIActivationWritesAfterDelayForSameProcess(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &fakeActivationNative{processID: 42, bundleID: testChrome, ok: true}
	c := newActivationUnderTest(native, enhancedUIAutomatic, &clock)

	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "write before the delay: %v", native.writes)
	}
	clock = clock.Add(49 * time.Millisecond)
	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "write at 49 ms: %v", native.writes)
	}
	clock = clock.Add(time.Millisecond)
	c.Poll()
	if !reflect.DeepEqual(native.writes, []int{42}) || !reflect.DeepEqual(native.enabled, []bool{false}) {
		require.FailNowf(t, "test failure", "writes = %v enabled = %v; want one write of false to 42", native.writes, native.enabled)
	}
	c.Poll()
	if len(native.writes) != 1 {
		require.FailNowf(t, "test failure", "repeated poll wrote again: %v", native.writes)
	}
}

func TestEnhancedUIActivationSkipsWhenFrontmostChanged(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &fakeActivationNative{processID: 42, bundleID: testChrome, ok: true}
	c := newActivationUnderTest(native, enhancedUIFrontmostDisable, &clock)
	c.Poll()
	native.processID, native.bundleID = 43, testSafari
	clock = clock.Add(time.Second)
	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "write for a process that is no longer frontmost: %v", native.writes)
	}
}

func TestEnhancedUIActivationRequiresSameBundleForPID(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &fakeActivationNative{processID: 42, bundleID: testChrome, ok: true}
	c := newActivationUnderTest(native, enhancedUIFrontmostDisable, &clock)
	c.Poll()
	native.bundleID = "com.google.Chrome.canary"
	clock = clock.Add(time.Second)
	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "write when the bundle of the pid changed: %v", native.writes)
	}
}

func TestEnhancedUIActivationAutomaticSkipsNonChromiumAndAssistive(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &fakeActivationNative{processID: 42, bundleID: testSafari, ok: true}
	c := newActivationUnderTest(native, enhancedUIAutomatic, &clock)
	c.Poll()
	clock = clock.Add(time.Second)
	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "automatic wrote for a non-Chromium application: %v", native.writes)
	}

	native = &fakeActivationNative{processID: 43, bundleID: testChrome, ok: true, assistive: true}
	c = newActivationUnderTest(native, enhancedUIAutomatic, &clock)
	c.Poll()
	clock = clock.Add(time.Second)
	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "automatic wrote with assistive technology on: %v", native.writes)
	}
}

func TestEnhancedUIActivationOffForOtherModes(t *testing.T) {
	for _, mode := range []enhancedUIMode{enhancedUIDisableEnable, enhancedUIDisableOnly} {
		clock := time.Unix(1000, 0)
		native := &fakeActivationNative{processID: 42, bundleID: testChrome, ok: true}
		c := newActivationUnderTest(native, mode, &clock)
		c.Poll()
		clock = clock.Add(time.Second)
		c.Poll()
		if len(native.writes) != 0 {
			require.FailNowf(t, "test failure", "mode %d wrote on activation: %v", mode, native.writes)
		}
	}
}

func TestEnhancedUIActivationFrontmostDisableWritesAnyApplication(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &fakeActivationNative{processID: 42, bundleID: testSafari, ok: true}
	c := newActivationUnderTest(native, enhancedUIFrontmostDisable, &clock)
	c.Poll()
	clock = clock.Add(time.Second)
	c.Poll()
	if !reflect.DeepEqual(native.writes, []int{42}) {
		require.FailNowf(t, "test failure", "frontmostDisable writes = %v; want [42]", native.writes)
	}
}

func TestEnhancedUIActivationNoFrontmostDoesNothing(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &fakeActivationNative{processID: 42, bundleID: testSafari, ok: false}
	c := newActivationUnderTest(native, enhancedUIFrontmostDisable, &clock)
	c.Poll()
	clock = clock.Add(time.Second)
	c.Poll()
	if len(native.writes) != 0 {
		require.FailNowf(t, "test failure", "writes without a frontmost application: %v", native.writes)
	}
}

func TestEnhancedUIModeSettingFromSession(t *testing.T) {
	defer setEnhancedUIMode(int(enhancedUIAutomatic))
	settings := DefaultSettings()
	settings.EnhancedUI = int(enhancedUIFrontmostDisable)
	newActionSession(settings)
	{
		got := currentEnhancedUIMode()
		require.Equalf(t, enhancedUIMode(enhancedUIFrontmostDisable), got, "session mode = %d; want %d", got, enhancedUIFrontmostDisable)
	}
}

func TestEnhancedUISettingDecodeAndRoundTrip(t *testing.T) {
	for want := 1; want <= 4; want++ {
		doc := fmt.Sprintf(`{"version":1,"enhancedUI":%d}`, want)
		got, err := DecodeSettings(strings.NewReader(doc))
		require.NoErrorf(t, err, "DecodeSettings(%s): %v", doc, err)
		require.Equalf(t, want, got.EnhancedUI, "DecodeSettings(%s) enhancedUI = %d; want %d", doc, got.EnhancedUI, want)
		s := DefaultSettings()
		s.EnhancedUI = want
		data := mustEncode(t, s)
		require.Containsf(t, string(data), fmt.Sprintf(`"enhancedUI": %d`, want), "encoded settings omit enhancedUI %d:\n%s", want, data)
		{
			got := decodeBytes(t, data).EnhancedUI
			require.Equalf(t, want, got, "round trip enhancedUI = %d; want %d", got, want)
		}
	}
	{
		got := DefaultSettings().EnhancedUI
		require.Equalf(t, int(int(enhancedUIAutomatic)), got, "default enhancedUI = %d; want 4", got)
	}
	{
		got := decodeBytes(t, mustEncode(t, DefaultSettings())).EnhancedUI
		require.Equalf(t, 4, got, "default round trip enhancedUI = %d; want 4", got)
	}
	zero := DefaultSettings()
	zero.EnhancedUI = 0
	{
		got := decodeBytes(t, mustEncode(t, zero)).EnhancedUI
		require.Equalf(t, 4, got, "zero snapshot round trip enhancedUI = %d; want 4", got)
	}
	rejected := []string{
		`{"version":1,"enhancedUI":5}`,
		`{"version":1,"enhancedUI":-1}`,
		`{"version":1,"enhancedUI":null}`,
		`{"version":1,"enhancedUI":1.5}`,
		`{"version":1,"enhancedUI":"automatic"}`,
	}
	for _, doc := range rejected {
		_, err := DecodeSettings(strings.NewReader(doc))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "enhancedUI"), "DecodeSettings(%s) err=%v; want rejection naming enhancedUI", doc, err)
	}
	bad := DefaultSettings()
	bad.EnhancedUI = 5
	{
		_, err := EncodeSettings(bad)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "enhancedUI"), "EncodeSettings(enhancedUI 5) err=%v; want rejection", err)
	}
}

func TestEnhancedUIRectangleImport(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport("", `"enhancedUI":{"int":2}`))
	require.Equalf(t, 2, settings.EnhancedUI, "imported enhancedUI = %d; want 2", settings.EnhancedUI)
	{
		_, ok := findRectangleNote(notes, importNoteImported, "defaults.enhancedUI")
		require.Truef(t, ok, "expected imported note for enhancedUI, got %+v", notes)
	}
	settings, notes = importRectangleString(t, rectangleExport("", `"enhancedUI":{"int":9}`))
	// Upstream's IntEnumDefault loads an unknown raw value as its
	// invalidValueFallback, which is disableEnable for enhancedUI.
	require.Equalf(t, int(int(enhancedUIDisableEnable)), settings.EnhancedUI, "unknown enhancedUI must fall back to disableEnable, got %d", settings.EnhancedUI)
	{
		_, ok := findRectangleNote(notes, importNoteImported, "defaults.enhancedUI")
		require.Truef(t, ok, "expected imported note for enhancedUI 9, got %+v", notes)
	}
}

// countingActivationNative counts the frontmost reads of fakeActivationNative.
type countingActivationNative struct {
	*fakeActivationNative
	reads int
}

func (f *countingActivationNative) FrontmostProcess() (int, string, bool) {
	f.reads++
	return f.fakeActivationNative.FrontmostProcess()
}

// With an activation count, an idle listener makes no frontmost read: Poll reads
// only after the count changes, and for enhancedUIActivationReads after that.
func TestEnhancedUIActivationIdleMakesNoNativeCall(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &countingActivationNative{fakeActivationNative: &fakeActivationNative{processID: 42, bundleID: testSafari, ok: true}}
	var activations uint64
	c := newEnhancedUIActivation(native, nil)
	c.mode = func() enhancedUIMode { return enhancedUIAutomatic }
	c.now = func() time.Time { return clock }
	c.activations = func() uint64 { return activations }
	tick := func(n int) {
		for range n {
			clock = clock.Add(100 * time.Millisecond)
			c.Poll()
		}
	}

	c.Poll() // the first active pass reads
	tick(100)
	if native.reads > 4 {
		require.FailNowf(t, "test failure", "frontmost read %d times in 10 idle seconds; want only the reads right after the start", native.reads)
	}
	reads := native.reads
	tick(100)
	if native.reads != reads {
		require.FailNowf(t, "test failure", "frontmost read %d times in 10 more idle seconds; want 0", native.reads-reads)
	}

	// An activation of Chrome is read and written after the delay.
	native.processID, native.bundleID = 43, testChrome
	activations++
	tick(2)
	if !reflect.DeepEqual(native.writes, []int{43}) {
		require.FailNowf(t, "test failure", "writes after an activation = %v; want [43]", native.writes)
	}
	reads = native.reads
	tick(100)
	if native.reads-reads > 3 {
		require.FailNowf(t, "test failure", "frontmost read %d times after the activation settled", native.reads-reads)
	}

	// The Accessibility answer can trail the notification: the activation is
	// counted while the read still names the previous process.
	activations++
	tick(1)
	native.processID = 44
	tick(1)
	if !reflect.DeepEqual(native.writes, []int{43}) {
		require.FailNowf(t, "test failure", "writes before the delay = %v", native.writes)
	}
	tick(1)
	if !reflect.DeepEqual(native.writes, []int{43, 44}) {
		require.FailNowf(t, "test failure", "writes after a trailing answer = %v; want [43 44]", native.writes)
	}
}

// A mode that never writes on activation makes no frontmost read, and switching to
// one that does reads on the next pass without waiting for an activation.
func TestEnhancedUIActivationOffModeMakesNoNativeCall(t *testing.T) {
	clock := time.Unix(1000, 0)
	native := &countingActivationNative{fakeActivationNative: &fakeActivationNative{processID: 42, bundleID: testChrome, ok: true}}
	mode := enhancedUIDisableEnable
	c := newEnhancedUIActivation(native, nil)
	c.mode = func() enhancedUIMode { return mode }
	c.now = func() time.Time { return clock }
	c.activations = func() uint64 { return 7 }
	for range 50 {
		clock = clock.Add(100 * time.Millisecond)
		c.Poll()
	}
	if native.reads != 0 {
		require.FailNowf(t, "test failure", "frontmost read %d times in a mode that never writes on activation", native.reads)
	}
	mode = enhancedUIFrontmostDisable
	c.Poll()
	clock = clock.Add(enhancedUIActivationDelay)
	c.Poll()
	if native.reads == 0 || !reflect.DeepEqual(native.writes, []int{42}) {
		require.FailNowf(t, "test failure", "reads = %d writes = %v after switching mode; want a read and [42]", native.reads, native.writes)
	}
}
