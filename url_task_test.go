package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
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
			require.Falsef(t, err != nil || !reflect.DeepEqual(got, tc.want), "ParseURL(%q) = %+v, %v; want %+v", tc.raw, got, err, tc.want)
		})
	}
}

func TestParseURLExecuteActionUnchanged(t *testing.T) {
	got, err := ParseURL("rectangle://execute-action?name=max&app-bundle-id=com.example.App")
	require.Falsef(t, err != nil || !reflect.DeepEqual(got, urlRequest{Action: "maximize"}), "got %+v, %v", got, err)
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
			require.Errorf(t, err, "ParseURL(%q) = %+v; expected error", tc.raw, got)
			require.Equalf(t, urlRequest{}, got, "ParseURL(%q) returned %+v with error", tc.raw, got)
			require.Containsf(t, err.Error(), tc.wantSubstring, "ParseURL(%q) error %q does not mention %q", tc.raw, err, tc.wantSubstring)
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
		require.FailNow(t, "frontmost application must not be consulted")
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
		require.FailNowf(t, "test failure", "task URL must not dispatch action %q", name)
		return nil
	}
	err := runOpenURL(args, &out, action, deps)
	return out.String(), err
}

func disabledAppsOf(t *testing.T, path string) []string {
	t.Helper()
	s, err := loadListenerConfig(path)
	require.NoErrorf(t, err, "reload %s: %v", path, err)
	return s.DisabledApps
}

func TestOpenURLTaskRequiresConfig(t *testing.T) {
	var rec taskRecorder
	_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App"}, rec.deps(noFrontmost(t)))
	require.Falsef(t, err == nil || err.Error() != "ignore-app requires --config so the change can be saved", "got %v", err)
	require.Equal(t, 0, rec.writes, "nothing may be written without --config")
}

func TestOpenURLTaskIgnoreAddsAndWrites(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.two", "--config", path}, rec.deps(noFrontmost(t)))
	require.NoError(t, err)
	require.Equalf(t, 1, rec.writes, "writes = %d; want 1", rec.writes)
	if want := []string{"com.example.one", "com.example.two"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		require.FailNowf(t, "test failure", "disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
	require.Containsf(t, out, "disabledApps now includes com.example.two; send SIGHUP", "output %q", out)
}

func TestOpenURLTaskIgnoreWhenPresentWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.one", "--config", path}, rec.deps(noFrontmost(t)))
	require.NoError(t, err)
	require.Equalf(t, 0, rec.writes, "writes = %d; want 0", rec.writes)
	require.Containsf(t, out, "com.example.one is already in disabledApps", "output %q", out)
	after, _ := os.ReadFile(path)
	require.True(t, bytes.Equal(before, after), "file changed although nothing was modified")
}

func TestOpenURLTaskUnignoreRemoves(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one", "com.example.two", "com.example.three"})
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.two", "--config", path}, rec.deps(noFrontmost(t)))
	require.NoError(t, err)
	require.Equalf(t, 1, rec.writes, "writes = %d; want 1", rec.writes)
	if want := []string{"com.example.one", "com.example.three"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		require.FailNowf(t, "test failure", "disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
	require.Containsf(t, out, "disabledApps no longer includes com.example.two; send SIGHUP", "output %q", out)
}

func TestOpenURLTaskUnignoreLastLeavesEmptyList(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.only"})
	var rec taskRecorder
	{
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.only", "--config", path}, rec.deps(noFrontmost(t)))
		require.NoError(t, err)
	}
	{
		got := disabledAppsOf(t, path)
		require.Lenf(t, got, 0, "disabledApps = %v; want empty", got)
	}
}

func TestOpenURLTaskUnignoreWhenAbsentWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, []string{"com.example.one"})
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	var rec taskRecorder
	out, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.two", "--config", path}, rec.deps(noFrontmost(t)))
	require.NoError(t, err)
	require.Equalf(t, 0, rec.writes, "writes = %d; want 0", rec.writes)
	require.Containsf(t, out, "com.example.two is not in disabledApps", "output %q", out)
	after, _ := os.ReadFile(path)
	require.True(t, bytes.Equal(before, after), "file changed although nothing was modified")
}

func TestOpenURLTaskUsesFrontmostWhenBundleIDOmitted(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	var rec taskRecorder
	{
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app", "--config", path}, rec.deps(fixedFrontmost("com.example.front", true)))
		require.NoError(t, err)
	}
	if want := []string{"com.example.front"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		require.FailNowf(t, "test failure", "disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestOpenURLTaskExplicitBundleIDIgnoresFrontmost(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	var rec taskRecorder
	{
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.explicit", "--config", path}, rec.deps(noFrontmost(t)))
		require.NoError(t, err)
	}
	if want := []string{"com.example.explicit"}; !reflect.DeepEqual(disabledAppsOf(t, path), want) {
		require.FailNowf(t, "test failure", "disabledApps = %v; want %v", disabledAppsOf(t, path), want)
	}
}

func TestOpenURLTaskFrontmostUnavailable(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	var rec taskRecorder
	for _, front := range []func() (string, bool){fixedFrontmost("", false), fixedFrontmost("com.example.x", false), fixedFrontmost("", true)} {
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app", "--config", path}, rec.deps(front))
		require.Falsef(t, err == nil || err.Error() != "could not identify the frontmost application; pass app-bundle-id", "got %v", err)
	}
	require.Equalf(t, 0, rec.writes, "writes = %d; want 0", rec.writes)
	after, _ := os.ReadFile(path)
	require.True(t, bytes.Equal(before, after), "file changed without an identified application")
}

func TestOpenURLTaskInvalidConfigWritesNothing(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	noErr(t, os.WriteFile(bad, []byte("{not json"), 0o600))
	var rec taskRecorder
	{
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", "--config", bad}, rec.deps(noFrontmost(t)))
		require.Error(t, err, "invalid config must fail")
	}
	require.Equal(t, 0, rec.writes, "invalid config must not be rewritten")
	{
		data, _ := os.ReadFile(bad)
		require.Equalf(t, string("{not json"), string(data), "invalid config was modified: %q", data)
	}
}

func TestOpenURLTaskMissingConfigFileWritesNothing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	var rec taskRecorder
	{
		_, err := runTaskForTest(t, []string{openURLCommand, "rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.App", "--config", missing}, rec.deps(noFrontmost(t)))
		require.Error(t, err, "missing config must fail")
	}
	{
		_, err := os.Stat(missing)
		require.ErrorIsf(t, err, os.ErrNotExist, "missing config was created: %v", err)
	}
	require.Equal(t, 0, rec.writes, "missing config must not be written")
}

func TestOpenURLTaskInvalidURLWritesNothing(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	var rec taskRecorder
	for _, raw := range []string{
		"rectangle://execute-task?name=IGNORE-APP&app-bundle-id=com.example.App",
		"rectangle://execute-task?name=ignore-app&app-bundle-id=",
		"rectangle://execute-task?name=ignore-app#frag",
	} {
		{
			_, err := runTaskForTest(t, []string{openURLCommand, raw, "--config", path}, rec.deps(noFrontmost(t)))
			require.Errorf(t, err, "%s: expected an error", raw)
		}
	}
	require.Equalf(t, 0, rec.writes, "writes = %d; want 0", rec.writes)
}

func TestApplyDisabledAppTaskDoesNotAlias(t *testing.T) {
	original := []string{"a", "b"}
	got, changed := applyDisabledAppTask(original, taskIgnoreApp, "c")
	require.Falsef(t, !changed || !reflect.DeepEqual(got, []string{"a", "b", "c"}) || !reflect.DeepEqual(original, []string{"a", "b"}), "ignore: got %v, %v; original %v", got, changed, original)
	got, changed = applyDisabledAppTask(original, taskUnignoreApp, "a")
	require.Falsef(t, !changed || !reflect.DeepEqual(got, []string{"b"}) || !reflect.DeepEqual(original, []string{"a", "b"}), "unignore: got %v, %v; original %v", got, changed, original)
}
