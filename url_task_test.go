package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseURLTaskValid(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want urlRequest
	}{
		{"ignore with bundle id", "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", urlRequest{Task: "ignore-app", BundleID: "com.example.App", HasBundleID: true}},
		{"unignore with bundle id", "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.App", urlRequest{Task: "unignore-app", BundleID: "com.example.App", HasBundleID: true}},
		{"ignore without bundle id", "rectangle://execute-task?name=ignore-app", urlRequest{Task: "ignore-app"}},
		{"unignore without bundle id", "rectangle://execute-task?name=unignore-app", urlRequest{Task: "unignore-app"}},
		{"uppercase scheme and host", "RECTANGLE://EXECUTE-TASK?name=ignore-app", urlRequest{Task: "ignore-app"}},
		{"first bundle id wins", "rectangle://execute-task?name=ignore-app&app-bundle-id=com.a&app-bundle-id=com.b", urlRequest{Task: "ignore-app", BundleID: "com.a", HasBundleID: true}},
		{"percent-encoded bundle id", "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example%2DApp", urlRequest{Task: "ignore-app", BundleID: "com.example-App", HasBundleID: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseURL(tc.raw)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseURL(%q) = %+v, %v; want %+v", tc.raw, got, err, tc.want)
			}
		})
	}
}

func TestParseURLExecuteActionUnchanged(t *testing.T) {
	got, err := ParseURL("rectangle://execute-action?name=max&app-bundle-id=com.example.App")
	if err != nil || !reflect.DeepEqual(got, urlRequest{Action: "maximize"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestParseURLTaskInvalid(t *testing.T) {
	cases := []struct {
		name, raw, wantSubstring string
	}{
		{"empty app-bundle-id", "rectangle://execute-task?name=ignore-app&app-bundle-id=", "empty"},
		{"app-bundle-id without value", "rectangle://execute-task?name=ignore-app&app-bundle-id", "empty"},
		{"leading whitespace", "rectangle://execute-task?name=ignore-app&app-bundle-id=%20com.example.App", "com.example.App"},
		{"trailing whitespace", "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App%0A", "surrounding whitespace"},
		{"unknown task", "rectangle://execute-task?name=toggle-app", "toggle-app"},
		{"uppercase task name", "rectangle://execute-task?name=IGNORE-APP", "IGNORE-APP"},
		{"mixed case unignore", "rectangle://execute-task?name=Unignore-App", "Unignore-App"},
		{"missing name", "rectangle://execute-task", "missing the name"},
		{"missing name with bundle id", "rectangle://execute-task?app-bundle-id=com.example.App", "missing the name"},
		{"empty name", "rectangle://execute-task?name=", "empty name"},
		{"user information", "rectangle://user@execute-task?name=ignore-app", "user information"},
		{"port", "rectangle://execute-task:8080?name=ignore-app", "port"},
		{"fragment", "rectangle://execute-task?name=ignore-app#x", "fragment"},
		{"path", "rectangle://execute-task/x?name=ignore-app", "path"},
		{"malformed query", "rectangle://execute-task?name=ignore-app&app-bundle-id=%", "query"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseURL(tc.raw)
			if err == nil {
				t.Fatalf("ParseURL(%q) = %+v; expected error", tc.raw, got)
			}
			if got != (urlRequest{}) {
				t.Fatalf("ParseURL(%q) returned %+v with error", tc.raw, got)
			}
			if !strings.Contains(err.Error(), tc.wantSubstring) {
				t.Fatalf("ParseURL(%q) error %q does not mention %q", tc.raw, err, tc.wantSubstring)
			}
		})
	}
}

// taskRecorder counts settings writes so tests can assert that nothing was
// written, while still writing through the real atomic writer.
type taskRecorder struct {
	writes int
}

func (r *taskRecorder) deps(frontmost func() (string, bool)) openURLDeps {
	return openURLDeps{
		frontmost: frontmost,
		write: func(path string, s SettingsSnapshot) error {
			r.writes++
			return WriteSettingsFile(path, s)
		},
	}
}

func noFrontmost(t *testing.T) func() (string, bool) {
	return func() (string, bool) {
		t.Fatal("frontmost application must not be consulted")
		return "", false
	}
}

func fixedFrontmost(id string, ok bool) func() (string, bool) {
	return func() (string, bool) { return id, ok }
}

func runTaskForTest(t *testing.T, args []string, deps openURLDeps) (string, error) {
	t.Helper()
	var out bytes.Buffer
	action := func(name string, _ SettingsSnapshot) error {
		t.Fatalf("task URL must not dispatch action %q", name)
		return nil
	}
	err := runOpenURL(args, &out, action, deps)
	return out.String(), err
}

func disabledAppsOf(t *testing.T, path string) []string {
	t.Helper()
	s, err := loadListenerConfig(path)
	if err != nil {
		t.Fatalf("reload %s: %v", path, err)
	}
	return s.DisabledApps
}

func TestOpenURLTaskRequiresConfig(t *testing.T) {
	var rec taskRecorder
	_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App"}, rec.deps(noFrontmost(t)))
	if err == nil || err.Error() != "ignore-app requires --config so the change can be saved" {
		t.Fatalf("got %v", err)
	}
	if rec.writes != 0 {
		t.Fatal("nothing may be written without --config")
	}
}

func TestOpenURLTaskIgnoreAddsAndWrites(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.two", "--config", path}, rec.deps(noFrontmost(t)))
	if err != nil {
		t.Fatal(err)
	}
	if rec.writes != 1 {
		t.Fatalf("writes = %d; want 1", rec.writes)
	}
	if want := []string{"com.example.one", "com.example.two"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
	if !strings.Contains(out, "disabledApps now includes com.example.two; send SIGHUP") {
		t.Fatalf("output %q", out)
	}
}

func TestOpenURLTaskIgnoreWhenPresentWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.one", "--config", path}, rec.deps(noFrontmost(t)))
	if err != nil {
		t.Fatal(err)
	}
	if rec.writes != 0 {
		t.Fatalf("writes = %d; want 0", rec.writes)
	}
	if !strings.Contains(out, "com.example.one is already in disabledApps") {
		t.Fatalf("output %q", out)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("file changed although nothing was modified")
	}
}

func TestOpenURLTaskUnignoreRemoves(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one", "com.example.two", "com.example.three"})
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.two", "--config", path}, rec.deps(noFrontmost(t)))
	if err != nil {
		t.Fatal(err)
	}
	if rec.writes != 1 {
		t.Fatalf("writes = %d; want 1", rec.writes)
	}
	if want := []string{"com.example.one", "com.example.three"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
	if !strings.Contains(out, "disabledApps no longer includes com.example.two; send SIGHUP") {
		t.Fatalf("output %q", out)
	}
}

func TestOpenURLTaskUnignoreLastLeavesEmptyList(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.only"})
	var rec taskRecorder
	if _, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.only", "--config", path}, rec.deps(noFrontmost(t))); err != nil {
		t.Fatal(err)
	}
	if got := disabledAppsOf(t, path); len(got) != 0 {
		t.Fatalf("disabledApps = %v; want empty", got)
	}
}

func TestOpenURLTaskUnignoreWhenAbsentWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.two", "--config", path}, rec.deps(noFrontmost(t)))
	if err != nil {
		t.Fatal(err)
	}
	if rec.writes != 0 {
		t.Fatalf("writes = %d; want 0", rec.writes)
	}
	if !strings.Contains(out, "com.example.two is not in disabledApps") {
		t.Fatalf("output %q", out)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("file changed although nothing was modified")
	}
}

func TestOpenURLTaskUsesFrontmostWhenBundleIDOmitted(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	var rec taskRecorder
	if _, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app", "--config", path}, rec.deps(fixedFrontmost("com.example.front", true))); err != nil {
		t.Fatal(err)
	}
	if want := []string{"com.example.front"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestOpenURLTaskExplicitBundleIDIgnoresFrontmost(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	var rec taskRecorder
	if _, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.explicit", "--config", path}, rec.deps(noFrontmost(t))); err != nil {
		t.Fatal(err)
	}
	if want := []string{"com.example.explicit"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		t.Fatalf("disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestOpenURLTaskFrontmostUnavailable(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec taskRecorder
	for _, front := range []func() (string, bool){fixedFrontmost("", false), fixedFrontmost("com.example.x", false), fixedFrontmost("", true)} {
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app", "--config", path}, rec.deps(front))
		if err == nil || err.Error() != "could not identify the frontmost application; pass app-bundle-id" {
			t.Fatalf("got %v", err)
		}
	}
	if rec.writes != 0 {
		t.Fatalf("writes = %d; want 0", rec.writes)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("file changed without an identified application")
	}
}

func TestOpenURLTaskInvalidConfigWritesNothing(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	var rec taskRecorder
	if _, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", "--config", bad}, rec.deps(noFrontmost(t))); err == nil {
		t.Fatal("invalid config must fail")
	}
	if rec.writes != 0 {
		t.Fatal("invalid config must not be rewritten")
	}
	if data, _ := os.ReadFile(bad); string(data) != "{not json" {
		t.Fatalf("invalid config was modified: %q", data)
	}
}

func TestOpenURLTaskMissingConfigFileWritesNothing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	var rec taskRecorder
	if _, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", "--config", missing}, rec.deps(noFrontmost(t))); err == nil {
		t.Fatal("missing config must fail")
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing config was created: %v", err)
	}
	if rec.writes != 0 {
		t.Fatal("missing config must not be written")
	}
}

func TestOpenURLTaskInvalidURLWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	var rec taskRecorder
	for _, raw := range []string{
		"rectangle://execute-task?name=IGNORE-APP&app-bundle-id=com.example.App",
		"rectangle://execute-task?name=ignore-app&app-bundle-id=",
		"rectangle://execute-task?name=ignore-app#frag",
	} {
		if _, err := runTaskForTest(t, []string{openURLCommand, raw, "--config", path}, rec.deps(noFrontmost(t))); err == nil {
			t.Fatalf("%s: expected an error", raw)
		}
	}
	if rec.writes != 0 {
		t.Fatalf("writes = %d; want 0", rec.writes)
	}
}

func TestApplyDisabledAppTaskDoesNotAlias(t *testing.T) {
	original := []string{"a", "b"}
	got, changed := applyDisabledAppTask(original, taskIgnoreApp, "c")
	if !changed || !reflect.DeepEqual(got, []string{"a", "b", "c"}) || !reflect.DeepEqual(original, []string{"a", "b"}) {
		t.Fatalf("ignore: got %v, %v; original %v", got, changed, original)
	}
	got, changed = applyDisabledAppTask(original, taskUnignoreApp, "a")
	if !changed || !reflect.DeepEqual(got, []string{"b"}) || !reflect.DeepEqual(original, []string{"a", "b"}) {
		t.Fatalf("unignore: got %v, %v; original %v", got, changed, original)
	}
}
