package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseActionURLValid(t *testing.T) {
	cases := []struct {
		name, raw, want string
	}{
		{"plain action", "rectangle://execute-action?name=left-half", "left-half"},
		{"alias resolves to canonical", "rectangle://execute-action?name=max", "maximize"},
		{"indexed display alias", "rectangle://execute-action?name=display-1", "display-one"},
		{"uppercase scheme and host", "RECTANGLE://EXECUTE-ACTION?name=right-half", "right-half"},
		{"trailing slash path", "rectangle://execute-action/?name=center", "center"},
		{"upstream alias left-side", "rectangle://execute-action?name=left-side", "left-half"},
		{"upstream alias right-side", "rectangle://execute-action?name=right-side", "right-half"},
		{"upstream alias bottom-side", "rectangle://execute-action?name=bottom-side", "bottom-half"},
		{"upstream alias top-side", "rectangle://execute-action?name=top-side", "top-half"},
		{"upstream alias center-section", "rectangle://execute-action?name=center-section", "center-half"},
		{"extra query parameters ignored", "rectangle://execute-action?foo=bar&name=top-half&baz=1", "top-half"},
		{"first name wins", "rectangle://execute-action?name=left-half&name=right-half", "left-half"},
		{"percent-encoded name", "rectangle://execute-action?name=left%2Dhalf", "left-half"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseActionURL(tc.raw)
			require.Falsef(t, err != nil || got != tc.want, "ParseActionURL(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		})
	}
}

func TestParseActionURLEveryCatalogueAction(t *testing.T) {
	for _, def := range ActionList() {
		raw := "rectangle://execute-action?name=" + def.Name
		got, err := ParseActionURL(raw)
		require.Falsef(t, err != nil || got != def.Name, "ParseActionURL(%q) = %q, %v; want %q", raw, got, err, def.Name)
	}
}

func TestParseActionURLInvalid(t *testing.T) {
	cases := []struct {
		name, raw, wantSubstring string
	}{
		{"http scheme", "http://execute-action?name=left-half", "scheme"},
		{"file scheme", "file://execute-action?name=left-half", "scheme"},
		{"empty scheme", "//execute-action?name=left-half", "scheme"},
		{"empty string", "", "empty"},
		{"non-URL garbage", "not a url at all", "scheme"},
		{"unparsable garbage", ":::", ""},
		{"missing host", "rectangle:?name=left-half", "host"},
		{"other host", "rectangle://other-action?name=left-half", "execute-action"},
		{"execute-task is not an action URL", "rectangle://execute-task?name=ignore-app", "execute-task"},
		{"execute-task unignore is not an action URL", "rectangle://execute-task?name=unignore-app&app-bundle-id=com.example.App", "execute-task"},
		{"missing name", "rectangle://execute-action", "missing the name"},
		{"missing name with other query", "rectangle://execute-action?foo=left-half", "missing the name"},
		{"empty name", "rectangle://execute-action?name=", "empty name"},
		{"first name empty", "rectangle://execute-action?name=&name=left-half", "empty name"},
		{"unknown name", "rectangle://execute-action?name=no-such-action", "no-such-action"},
		{"shell metacharacters", "rectangle://execute-action?name=left-half;rm%20-rf%20~", ""},
		{"shell substitution", "rectangle://execute-action?name=$(id)", "$(id)"},
		{"path traversal", "rectangle://execute-action?name=../../etc/passwd", ""},
		{"user info", "rectangle://user@execute-action?name=left-half", "user information"},
		{"port", "rectangle://execute-action:8080?name=left-half", "port"},
		{"empty port", "rectangle://execute-action:?name=left-half", "port"},
		{"fragment", "rectangle://execute-action?name=left-half#x", "fragment"},
		{"empty fragment", "rectangle://execute-action?name=left-half#", "fragment"},
		{"non-empty path", "rectangle://execute-action/left?name=left-half", "path"},
		{"encoded slash path", "rectangle://execute-action/%2F?name=left-half", "path"},
		{"malformed percent-encoding in name", "rectangle://execute-action?name=%zz", "query"},
		{"malformed percent-encoding in host", "rectangle://execute%zz?name=left-half", ""},
		{"malformed query", "rectangle://execute-action?name=left-half&bad=%", "query"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseActionURL(tc.raw)
			require.Errorf(t, err, "ParseActionURL(%q) = %q; expected error", tc.raw, got)
			require.Equalf(t, string(""), got, "ParseActionURL(%q) returned action %q with error", tc.raw, got)
			require.Falsef(t, tc.wantSubstring != "" && !strings.Contains(err.Error(), tc.wantSubstring), "ParseActionURL(%q) error %q does not mention %q", tc.raw, err, tc.wantSubstring)
		})
	}
}

func TestParseActionURLRejectsOverlongInput(t *testing.T) {
	raw := "rectangle://execute-action?name=left-half&pad=" + strings.Repeat("a", maxActionURLBytes)
	{
		_, err := ParseActionURL(raw)
		require.Error(t, err, "overlong URL must be rejected")
	}
	atLimit := "rectangle://execute-action?name=left-half&pad=" + strings.Repeat("a", maxActionURLBytes-len("rectangle://execute-action?name=left-half&pad="))
	require.Lenf(t, atLimit, maxActionURLBytes, "test setup: length %d", len(atLimit))
	{
		got, err := ParseActionURL(atLimit)
		require.Falsef(t, err != nil || got != "left-half", "URL at the limit: got %q, %v", got, err)
	}
}

func TestParseActionURLRestoreMatchesOneShot(t *testing.T) {
	got, err := ParseActionURL("rectangle://execute-action?name=restore")
	require.Falsef(t, err != nil || got != "restore", "got %q, %v", got, err)
	noOpen := func() (historyWindow, error) { require.FailNow(t, "restore must not open a window"); return nil, nil }
	noDisplays := func() ([]Display, int, error) {
		require.FailNow(t, "restore must not read displays")
		return nil, 0, nil
	}
	{
		err := performOneShotPlacement(got, DefaultSettings(), oneShotPlacementDeps{
			open:           noOpen,
			displays:       noDisplays,
			cursorLocation: cursorLocation,
			warpCursor:     warpCursor,
		}, nil)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "running listener session"), "restore via URL: got %v", err)
	}
}

func TestOpenURLCommandParsing(t *testing.T) {
	cmd, path, help, err := parseCommand([]string{openURLCommand, "rectangle://execute-action?name=left-half"})
	require.Falsef(t, err != nil || help || cmd != openURLCommand || path != "", "got %q %q %v %v", cmd, path, help, err)
	cmd, path, help, err = parseCommand([]string{openURLCommand, "rectangle://execute-action?name=left-half", "--config", "f.json"})
	require.Falsef(t, err != nil || help || cmd != openURLCommand || path != "f.json", "got %q %q %v %v", cmd, path, help, err)
	for _, args := range [][]string{
		{openURLCommand},
		{openURLCommand, ""},
		{openURLCommand, "--config", "f.json"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "extra"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--config"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--config", ""},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--stdin", "x"},
	} {
		{
			_, _, _, err := parseCommand(args)
			require.Errorf(t, err, "expected %v to be rejected", args)
		}
	}
	require.False(t, IsAction(openURLCommand), "open-url must not be an action name")
	{
		_, ok := LookupAction(openURLCommand)
		require.False(t, ok, "open-url must not resolve as an action")
	}
}

func TestExistingCommandsUnchangedByOpenURL(t *testing.T) {
	cases := []struct {
		args            []string
		cmd, path       string
		help, wantError bool
	}{
		{args: []string{"left-half"}, cmd: "left-half"},
		{args: []string{"max", "--config", "s.json"}, cmd: "max", path: "s.json"},
		{args: []string{"actions"}, cmd: "actions"},
		{args: []string{"restore"}, cmd: "restore"},
		{args: []string{"open-url"}, wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			cmd, path, help, err := parseCommand(tc.args)
			if tc.wantError {
				require.Errorf(t, err, "%v: expected error", tc.args)
				return
			}
			require.Falsef(t, err != nil || help != tc.help || cmd != tc.cmd || path != tc.path, "%v: got %q %q %v %v", tc.args, cmd, path, help, err)
		})
	}
}

func TestOpenURLDispatchesCanonicalActionWithSettings(t *testing.T) {
	const url = "rectangle://execute-action?name=max"
	t.Run("without config uses defaults", func(t *testing.T) {
		var calls []string
		var got []SettingsSnapshot
		fake := func(action string, settings SettingsSnapshot) error {
			calls = append(calls, action)
			got = append(got, settings)
			return nil
		}
		noErr(t, execute([]string{openURLCommand, url}, io.Discard, io.Discard, fake, noListenFunc(t)))
		require.Equalf(t, []string{"maximize"}, calls, "dispatched %v; want [maximize]", calls)
		want, err := loadListenerConfig("")
		require.NoError(t, err)
		require.Equal(t, want, got[0], "settings differ from the default one-shot settings")
	})
	t.Run("with config uses loaded settings", func(t *testing.T) {
		path := writeOpenURLSettings(t, []string{"com.example.Skipped"})
		var calls []string
		var got []SettingsSnapshot
		fake := func(action string, settings SettingsSnapshot) error {
			calls = append(calls, action)
			got = append(got, settings)
			return nil
		}
		noErr(t, execute([]string{openURLCommand, url, "--config", path}, io.Discard, io.Discard, fake, noListenFunc(t)))
		require.Equalf(t, []string{"maximize"}, calls, "dispatched %v; want [maximize]", calls)
		want, err := loadListenerConfig(path)
		require.NoError(t, err)
		if !reflect.DeepEqual(got[0], want) || !reflect.DeepEqual(got[0].DisabledApps, []string{"com.example.Skipped"}) {
			require.FailNowf(t, "test failure", "settings %+v do not match the config file", got[0])
		}
	})
}

func TestOpenURLInvalidNeverDispatches(t *testing.T) {
	path := writeOpenURLSettings(t, nil)
	cases := [][]string{
		{openURLCommand, "http://execute-action?name=left-half"},
		{openURLCommand, "rectangle://execute-task?name=ignore-app"},
		{openURLCommand, "rectangle://execute-action?name=no-such-action"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--config", path + ".missing"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--config"},
		{openURLCommand, "rectangle://execute-action?name=left-half&bad=%"},
	}
	for _, args := range cases {
		fake := func(action string, _ SettingsSnapshot) error {
			require.FailNowf(t, "test failure", "%v: must not dispatch %q", args, action)
			return nil
		}
		{
			err := execute(args, io.Discard, io.Discard, fake, noListenFunc(t))
			require.Errorf(t, err, "%v: expected an error", args)
		}
	}
}

func TestOpenURLConfigLoadFailureNeverDispatches(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	noErr(t, os.WriteFile(bad, []byte("{not json"), 0o600))
	fake := func(action string, _ SettingsSnapshot) error {
		require.FailNowf(t, "test failure", "config failure must not dispatch %q", action)
		return nil
	}
	{
		err := execute([]string{openURLCommand, "rectangle://execute-action?name=left-half", "--config", bad}, io.Discard, io.Discard, fake, noListenFunc(t))
		require.Error(t, err, "invalid config must fail")
	}
}

func noListenFunc(t *testing.T) func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
	return func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		require.FailNow(t, "open-url must not start the listener")
		return nil
	}
}

func writeOpenURLSettings(t *testing.T, disabledApps []string) string {
	t.Helper()
	settings := DefaultSettings()
	settings.DisabledApps = disabledApps
	data, err := EncodeSettings(settings)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, os.WriteFile(path, data, 0o600))
	return path
}
