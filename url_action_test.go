package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
			if err != nil || got != tc.want {
				t.Fatalf("ParseActionURL(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
			}
		})
	}
}

func TestParseActionURLEveryCatalogueAction(t *testing.T) {
	for _, def := range ActionList() {
		raw := "rectangle://execute-action?name=" + def.Name
		got, err := ParseActionURL(raw)
		if err != nil || got != def.Name {
			t.Fatalf("ParseActionURL(%q) = %q, %v; want %q", raw, got, err, def.Name)
		}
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
			if err == nil {
				t.Fatalf("ParseActionURL(%q) = %q; expected error", tc.raw, got)
			}
			if got != "" {
				t.Fatalf("ParseActionURL(%q) returned action %q with error", tc.raw, got)
			}
			if tc.wantSubstring != "" && !strings.Contains(err.Error(), tc.wantSubstring) {
				t.Fatalf("ParseActionURL(%q) error %q does not mention %q", tc.raw, err, tc.wantSubstring)
			}
		})
	}
}

func TestParseActionURLRejectsOverlongInput(t *testing.T) {
	raw := "rectangle://execute-action?name=left-half&pad=" + strings.Repeat("a", maxActionURLBytes)
	if _, err := ParseActionURL(raw); err == nil {
		t.Fatal("overlong URL must be rejected")
	}
	atLimit := "rectangle://execute-action?name=left-half&pad=" + strings.Repeat("a", maxActionURLBytes-len("rectangle://execute-action?name=left-half&pad="))
	if len(atLimit) != maxActionURLBytes {
		t.Fatalf("test setup: length %d", len(atLimit))
	}
	if got, err := ParseActionURL(atLimit); err != nil || got != "left-half" {
		t.Fatalf("URL at the limit: got %q, %v", got, err)
	}
}

func TestParseActionURLRestoreMatchesOneShot(t *testing.T) {
	got, err := ParseActionURL("rectangle://execute-action?name=restore")
	if err != nil || got != "restore" {
		t.Fatalf("got %q, %v", got, err)
	}
	noOpen := func() (historyWindow, error) { t.Fatal("restore must not open a window"); return nil, nil }
	noDisplays := func() ([]Display, int, error) { t.Fatal("restore must not read displays"); return nil, 0, nil }
	if err := performOneShotAction(got, DefaultSettings(), noOpen, noDisplays); err == nil || !strings.Contains(err.Error(), "running listener session") {
		t.Fatalf("restore via URL: got %v", err)
	}
}

func TestOpenURLCommandParsing(t *testing.T) {
	cmd, path, help, err := parseCommand([]string{openURLCommand, "rectangle://execute-action?name=left-half"})
	if err != nil || help || cmd != openURLCommand || path != "" {
		t.Fatalf("got %q %q %v %v", cmd, path, help, err)
	}
	cmd, path, help, err = parseCommand([]string{openURLCommand, "rectangle://execute-action?name=left-half", "--config", "f.json"})
	if err != nil || help || cmd != openURLCommand || path != "f.json" {
		t.Fatalf("got %q %q %v %v", cmd, path, help, err)
	}
	for _, args := range [][]string{
		{openURLCommand},
		{openURLCommand, ""},
		{openURLCommand, "--config", "f.json"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "extra"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--config"},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--config", ""},
		{openURLCommand, "rectangle://execute-action?name=left-half", "--stdin", "x"},
	} {
		if _, _, _, err := parseCommand(args); err == nil {
			t.Fatalf("expected %v to be rejected", args)
		}
	}
	if IsAction(openURLCommand) {
		t.Fatal("open-url must not be an action name")
	}
	if _, ok := LookupAction(openURLCommand); ok {
		t.Fatal("open-url must not resolve as an action")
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
		cmd, path, help, err := parseCommand(tc.args)
		if tc.wantError {
			if err == nil {
				t.Fatalf("%v: expected error", tc.args)
			}
			continue
		}
		if err != nil || help != tc.help || cmd != tc.cmd || path != tc.path {
			t.Fatalf("%v: got %q %q %v %v", tc.args, cmd, path, help, err)
		}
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
		if err := execute([]string{openURLCommand, url}, io.Discard, io.Discard, fake, noListenFunc(t)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(calls, []string{"maximize"}) {
			t.Fatalf("dispatched %v; want [maximize]", calls)
		}
		want, err := loadListenerConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[0], want) {
			t.Fatal("settings differ from the default one-shot settings")
		}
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
		if err := execute([]string{openURLCommand, url, "--config", path}, io.Discard, io.Discard, fake, noListenFunc(t)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(calls, []string{"maximize"}) {
			t.Fatalf("dispatched %v; want [maximize]", calls)
		}
		want, err := loadListenerConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[0], want) || !reflect.DeepEqual(got[0].DisabledApps, []string{"com.example.Skipped"}) {
			t.Fatalf("settings %+v do not match the config file", got[0])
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
			t.Fatalf("%v: must not dispatch %q", args, action)
			return nil
		}
		if err := execute(args, io.Discard, io.Discard, fake, noListenFunc(t)); err == nil {
			t.Fatalf("%v: expected an error", args)
		}
	}
}

func TestOpenURLConfigLoadFailureNeverDispatches(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := func(action string, _ SettingsSnapshot) error {
		t.Fatalf("config failure must not dispatch %q", action)
		return nil
	}
	if err := execute([]string{openURLCommand, "rectangle://execute-action?name=left-half", "--config", bad}, io.Discard, io.Discard, fake, noListenFunc(t)); err == nil {
		t.Fatal("invalid config must fail")
	}
}

func noListenFunc(t *testing.T) func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
	return func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		t.Fatal("open-url must not start the listener")
		return nil
	}
}

func writeOpenURLSettings(t *testing.T, disabledApps []string) string {
	t.Helper()
	settings := DefaultSettings()
	settings.DisabledApps = disabledApps
	data, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
