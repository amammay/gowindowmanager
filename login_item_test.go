package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// newTestLoginItemAgent returns a LaunchAgent over a temporary directory tree and
// a real executable file, so status can see the program. Nothing outside the
// temporary directory is read or written.
func newTestLoginItemAgent(t *testing.T) (*loginItemAgent, string) {
	t.Helper()
	root := t.TempDir()
	exe := filepath.Join(root, "bin", "gowindowmanager")
	noErr(t, os.MkdirAll(filepath.Dir(exe), 0o755))
	noErr(t, os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755))
	agent := &loginItemAgent{
		plistPath:  filepath.Join(root, "LaunchAgents", loginItemLabel+".plist"),
		logDir:     filepath.Join(root, "Logs", loginItemLogDirName),
		executable: func() (string, error) { return exe, nil },
	}
	return agent, exe
}

// withHome points HOME at a temporary directory for the test, which moves the
// LaunchAgent, the log directory and the listener's lock file out of the user's
// real home.
func withHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// requireWellFormedXML fails the test when data is not well-formed XML.
func requireWellFormedXML(t *testing.T, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		require.NoErrorf(t, err, "plist is not well-formed XML: %v\n%s", err, data)
	}
}

// leftoverLoginItemTemps lists temporary files that an install left in dir.
func leftoverLoginItemTemps(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".*.tmp-*"))
	require.NoError(t, err)
	return matches
}

func TestLoginItemPlistLayout(t *testing.T) {
	agent, exe := newTestLoginItemAgent(t)
	path, err := agent.Install("", false)
	require.NoError(t, err)
	if path != agent.plistPath {
		require.FailNowf(t, "test failure", "Install returned %q; want %q", path, agent.plistPath)
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	requireWellFormedXML(t, data)
	text := string(data)
	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"`,
		"<key>Label</key>\n\t<string>io.github.amammay.gowindowmanager</string>",
		"<key>ProgramArguments</key>\n\t<array>\n\t\t<string>" + exe + "</string>\n\t\t<string>listen</string>\n\t</array>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>ProcessType</key>\n\t<string>Interactive</string>",
		"<key>StandardOutPath</key>\n\t<string>" + filepath.Join(agent.logDir, loginItemOutLog) + "</string>",
		"<key>StandardErrorPath</key>\n\t<string>" + filepath.Join(agent.logDir, loginItemErrLog) + "</string>",
	} {
		require.Containsf(t, text, want, "plist lacks %q:\n%s", want, text)
	}
	require.Falsef(t, strings.Contains(text, "--config") || strings.Contains(text, "--menu-bar"), "plist without options names one:\n%s", text)
}

func TestLoginItemPlistEscapesValues(t *testing.T) {
	program := `/Users/a&b/<tools>/"rect'go"`
	data, err := encodeLoginItemPlist(loginItemLabel, []string{program, "listen", "--config", "/x/y & z.json"}, "/out.log", "/err.log")
	require.NoError(t, err)
	requireWellFormedXML(t, data)
	text := string(data)
	want := `<string>/Users/a&amp;b/&lt;tools&gt;/&quot;rect&apos;go&quot;</string>`
	require.Falsef(t, !strings.Contains(text, want) || !strings.Contains(text, "<string>/x/y &amp; z.json</string>"), "values are not escaped:\n%s", text)
	require.NotContainsf(t, text, "a&b", "a raw ampersand reached the plist:\n%s", text)
	got, err := loginItemProgram(data)
	require.NoError(t, err)
	require.Equalf(t, program, got, "decoded program = %q; want the unescaped %q", got, program)
}

func TestLoginItemPlistRejectsValuesXMLCannotCarry(t *testing.T) {
	for _, value := range []string{"bad\x01control", "invalid\xffutf8", "not\uFFFEnoncharacter"} {
		{
			_, err := encodeLoginItemPlist(loginItemLabel, []string{value}, "/out.log", "/err.log")
			require.Errorf(t, err, "encodeLoginItemPlist accepted %q", value)
		}
	}
	// Tab, newline and carriage return are allowed in XML text.
	{
		_, err := encodeLoginItemPlist(loginItemLabel, []string{"tab\tnl\ncr\r"}, "/out.log", "/err.log")
		require.NoErrorf(t, err, "encodeLoginItemPlist rejected allowed whitespace: %v", err)
	}
}

func TestLoginItemArguments(t *testing.T) {
	exe := "/opt/gowindowmanager"
	got, err := loginItemArguments(exe, "", false)
	require.Falsef(t, err != nil || !equalStrings(got, []string{exe, "listen"}), "no options = %q %v", got, err)
	got, err = loginItemArguments(exe, "", true)
	require.Falsef(t, err != nil || !equalStrings(got, []string{exe, "listen", "--menu-bar"}), "menu bar only = %q %v", got, err)
	got, err = loginItemArguments(exe, "settings.json", true)
	require.NoError(t, err)
	absolute, err := filepath.Abs("settings.json")
	require.NoError(t, err)
	require.Truef(t, equalStrings(got, []string{exe, "listen", "--config", absolute, "--menu-bar"}), "config and menu bar = %q; want the absolute config path", got)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestLoginItemInstallIsIdempotentAndAtomic(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	config := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, WriteSettingsFile(config, DefaultSettings()))
	{
		_, err := agent.Install(config, true)
		require.NoError(t, err)
	}
	first, err := os.ReadFile(agent.plistPath)
	require.NoError(t, err)
	{
		_, err := agent.Install(config, true)
		require.NoError(t, err)
	}
	second, err := os.ReadFile(agent.plistPath)
	require.NoError(t, err)
	require.True(t, bytes.Equal(first, second), "a second install with the same arguments changed the plist")
	info, err := os.Stat(agent.plistPath)
	require.NoError(t, err)
	if info.Mode().Perm() != 0o644 {
		require.FailNowf(t, "test failure", "plist mode = %o; want 644", info.Mode().Perm())
	}
	logInfo, err := os.Stat(agent.logDir)
	require.NoError(t, err)
	if !logInfo.IsDir() || logInfo.Mode().Perm() != 0o700 {
		require.FailNowf(t, "test failure", "log directory mode = %v; want a directory with mode 0700", logInfo.Mode())
	}
	{
		temps := leftoverLoginItemTemps(t, filepath.Dir(agent.plistPath))
		require.Emptyf(t, temps, "install left temporary files: %v", temps)
	}
	args := plistArguments(t, second)
	absolute, err := filepath.Abs(config)
	require.NoError(t, err)
	if !equalStrings(args[2:], []string{"--config", absolute, "--menu-bar"}) {
		require.FailNowf(t, "test failure", "arguments after listen = %q", args[2:])
	}
}

// plistArguments returns ProgramArguments of a plist written by encodeLoginItemPlist.
func plistArguments(t *testing.T, data []byte) []string {
	t.Helper()
	var values []string
	dec := xml.NewDecoder(bytes.NewReader(data))
	inArgs := false
	var key string
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "key":
				noErr(t, dec.DecodeElement(&key, &el))
				inArgs = key == "ProgramArguments"
			case "string":
				if inArgs {
					var v string
					noErr(t, dec.DecodeElement(&v, &el))
					values = append(values, v)
				}
			}
		case xml.EndElement:
			if el.Name.Local == "array" {
				inArgs = false
			}
		}
	}
	return values
}

func TestLoginItemInstallReplacesChangedArguments(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	{
		_, err := agent.Install("", false)
		require.NoError(t, err)
	}
	before, _ := os.ReadFile(agent.plistPath)
	{
		_, err := agent.Install("", true)
		require.NoError(t, err)
	}
	after, _ := os.ReadFile(agent.plistPath)
	require.False(t, bytes.Equal(before, after), "a changed --menu-bar did not change the plist")
	{
		args := plistArguments(t, after)
		require.Equalf(t, "--menu-bar", args[len(args)-1], "arguments = %q; want --menu-bar last", args)
	}
}

func TestLoginItemFailedPublishKeepsPreviousPlist(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	{
		_, err := agent.Install("", false)
		require.NoError(t, err)
	}
	previous, err := os.ReadFile(agent.plistPath)
	require.NoError(t, err)
	original := renameLoginItemFile
	renameLoginItemFile = func(string, string) error { return errors.New("injected rename failure") }
	t.Cleanup(func() { renameLoginItemFile = original })

	{
		_, err := agent.Install("", true)
		require.Error(t, err, "Install succeeded although the rename failed")
	}
	current, err := os.ReadFile(agent.plistPath)
	require.NoError(t, err)
	require.True(t, bytes.Equal(previous, current), "a failed install changed the published plist")
	{
		temps := leftoverLoginItemTemps(t, filepath.Dir(agent.plistPath))
		require.Emptyf(t, temps, "failed install left temporary files: %v", temps)
	}
}

func TestLoginItemRemove(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	removed, err := agent.Remove()
	require.Falsef(t, err != nil || removed, "Remove with no plist = %v %v; want false and no error", removed, err)
	{
		_, err := agent.Install("", false)
		require.NoError(t, err)
	}
	removed, err = agent.Remove()
	require.Falsef(t, err != nil || !removed, "Remove = %v %v; want true", removed, err)
	{
		_, err := os.Stat(agent.plistPath)
		require.ErrorIsf(t, err, fs.ErrNotExist, "plist still present after remove: %v", err)
	}
	{
		removed, err := agent.Remove()
		require.Falsef(t, err != nil || removed, "second Remove = %v %v; want false and no error", removed, err)
	}
}

func TestLoginItemStatus(t *testing.T) {
	agent, exe := newTestLoginItemAgent(t)
	status, err := agent.Status()
	require.Falsef(t, err != nil || status.Plist || status.Installed, "no plist: status=%+v err=%v", status, err)
	{
		_, err := agent.Install("", false)
		require.NoError(t, err)
	}
	status, err = agent.Status()
	require.Falsef(t, err != nil || !status.Installed || !status.Plist || status.Program != exe || status.PlistPath != agent.plistPath, "installed: status=%+v err=%v", status, err)
	noErr(t, os.Remove(exe))
	status, err = agent.Status()
	require.Falsef(t, err != nil || status.Installed || !status.Plist || status.Program != exe, "program missing: status=%+v err=%v; want the plist without an installed agent", status, err)
}

func TestLoginItemStatusRejectsMalformedPlist(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	noErr(t, os.MkdirAll(filepath.Dir(agent.plistPath), 0o755))
	for _, body := range []string{
		"<plist><dict><key>Label</key><string>x</string></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><string>not-an-array</string></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><array/></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><array><string></string></array></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><array><string>/a/b</string>",
	} {
		noErr(t, os.WriteFile(agent.plistPath, []byte(body), 0o644))
		{
			_, err := agent.Status()
			require.Errorf(t, err, "Status accepted %q", body)
		}
	}
}

func TestDefaultLoginItemAgentUsesHome(t *testing.T) {
	home := withHome(t)
	agent, err := defaultLoginItemAgent()
	require.NoError(t, err)
	if want := filepath.Join(home, "Library", "LaunchAgents", "io.github.amammay.gowindowmanager.plist"); agent.plistPath != want {
		require.FailNowf(t, "test failure", "plistPath = %q; want %q", agent.plistPath, want)
	}
	if want := filepath.Join(home, "Library", "Logs", "gowindowmanager"); agent.logDir != want {
		require.FailNowf(t, "test failure", "logDir = %q; want %q", agent.logDir, want)
	}
}

func TestParseLoginItemArgs(t *testing.T) {
	valid := []struct {
		name string
		args []string
		want loginItemArgs
	}{
		{"install", []string{"login-item", "install"}, loginItemArgs{verb: "install"}},
		{"install with menu bar", []string{"login-item", "install", "--menu-bar"}, loginItemArgs{verb: "install", menuBar: true}},
		{"install with config before menu bar", []string{"login-item", "install", "--config", "a.json", "--menu-bar"}, loginItemArgs{verb: "install", configPath: "a.json", menuBar: true}},
		{"install with menu bar before config", []string{"login-item", "install", "--menu-bar", "--config", "a.json"}, loginItemArgs{verb: "install", configPath: "a.json", menuBar: true}},
		{"remove", []string{"login-item", "remove"}, loginItemArgs{verb: "remove"}},
		{"status", []string{"login-item", "status"}, loginItemArgs{verb: "status"}},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseLoginItemArgs(tc.args)
			require.Falsef(t, err != nil || got != tc.want, "parseLoginItemArgs(%q) = %+v %v; want %+v", tc.args, got, err, tc.want)
			command, path, help, err := parseCommand(tc.args)
			require.Falsef(t, err != nil || help || command != loginItemCommand || path != tc.want.configPath, "parseCommand(%q) = %q %q %v %v", tc.args, command, path, help, err)
		})
	}
	invalid := [][]string{
		{"login-item"},
		{"login-item", "enable"},
		{"login-item", "install", "extra"},
		{"login-item", "install", "--config"},
		{"login-item", "install", "--config", ""},
		{"login-item", "install", "--config", "--menu-bar"},
		{"login-item", "install", "--config", "a.json", "--config", "b.json"},
		{"login-item", "install", "--menu-bar", "--menu-bar"},
		{"login-item", "status", "--config", "a.json"},
		{"login-item", "remove", "--menu-bar"},
		{"login-item", "status", "--menu-bar"},
	}
	for _, args := range invalid {
		{
			_, err := parseLoginItemArgs(args)
			require.Errorf(t, err, "parseLoginItemArgs(%q) accepted invalid arguments", args)
		}
		{
			_, _, _, err := parseCommand(args)
			require.Errorf(t, err, "parseCommand(%q) accepted invalid arguments", args)
		}
	}
}

func TestLoginItemCommandInstallStatusRemove(t *testing.T) {
	home := withHome(t)
	plist := filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist")
	config := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, WriteSettingsFile(config, DefaultSettings()))
	noAction := func(action string, _ SettingsSnapshot) error {
		require.FailNowf(t, "test failure", "login-item must not run action %q", action)
		return nil
	}
	noListen := func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		require.FailNow(t, "login-item must not start the listener")
		return nil
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := execute(append([]string{loginItemCommand}, args...), &out, io.Discard, noAction, noListen)
		return out.String(), err
	}

	{
		out, err := run("status")
		require.Falsef(t, err != nil || out != "not installed\n", "status before install = %q %v", out, err)
	}
	{
		out, err := run("remove")
		require.Falsef(t, err != nil || out != "not installed\n", "remove when absent = %q %v", out, err)
	}
	{
		out, err := run("install", "--config", config, "--menu-bar")
		require.Falsef(t, err != nil || out != "installed: "+plist+"\n", "install = %q %v", out, err)
	}
	{
		out, err := run("status")
		require.Falsef(t, err != nil || out != "installed: "+plist+"\n", "status after install = %q %v", out, err)
	}
	data, err := os.ReadFile(plist)
	require.NoError(t, err)
	{
		args := plistArguments(t, data)
		require.Falsef(t, args[len(args)-1] != "--menu-bar" || args[2] != "--config", "installed arguments = %q", args)
	}
	{
		out, err := run("remove")
		require.Falsef(t, err != nil || out != "removed: "+plist+"\n", "remove = %q %v", out, err)
	}
	{
		out, err := run("status")
		require.Falsef(t, err != nil || out != "not installed\n", "status after remove = %q %v", out, err)
	}
	{
		_, err := os.Stat(plist)
		require.ErrorIsf(t, err, fs.ErrNotExist, "remove left the plist: %v", err)
	}
}

func TestLoginItemCommandRefusesInvalidConfig(t *testing.T) {
	home := withHome(t)
	bad := filepath.Join(t.TempDir(), "bad.json")
	noErr(t, os.WriteFile(bad, []byte("{not json"), 0o600))
	var out bytes.Buffer
	err := execute([]string{loginItemCommand, "install", "--config", bad}, &out, io.Discard, func(string, SettingsSnapshot) error { return nil }, nil)
	require.Error(t, err, "install accepted an invalid config")
	{
		_, statErr := os.Stat(filepath.Join(home, "Library", "LaunchAgents"))
		require.ErrorIsf(t, statErr, fs.ErrNotExist, "a refused install wrote LaunchAgents: %v", statErr)
	}
}

func TestLoginItemStatusReportsStaleProgram(t *testing.T) {
	agent, exe := newTestLoginItemAgent(t)
	{
		_, err := agent.Install("", false)
		require.NoError(t, err)
	}
	noErr(t, os.Remove(exe))
	var out bytes.Buffer
	noErr(t, runLoginItemCommand(loginItemArgs{verb: "status"}, agent, &launchAgentBackend{agent: agent}, &out))
	if !strings.HasPrefix(out.String(), "not installed\n") || !strings.Contains(out.String(), exe+", which does not exist") {
		require.FailNowf(t, "test failure", "stale status output = %q", out.String())
	}
}

// runListenWithHome runs execute for listen against a fake listener and returns
// what it logged to stderr.
func runListenWithHome(t *testing.T, args ...string) string {
	t.Helper()
	var errOut bytes.Buffer
	err := execute(append([]string{"listen"}, args...), io.Discard, &errOut, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		return nil
	})
	require.NoError(t, err)
	return errOut.String()
}

func TestListenInstallsLaunchAgentWhenSettingIsOn(t *testing.T) {
	home := withHome(t)
	plist := filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist")
	config := filepath.Join(t.TempDir(), "settings.json")
	settings := DefaultSettings()
	settings.LaunchOnLogin = true
	noErr(t, WriteSettingsFile(config, settings))
	errText := runListenWithHome(t, "--config", config, "--menu-bar")
	require.Containsf(t, errText, "launchOnLogin is on and the login item was missing; installed "+plist, "stderr = %q; want one install line", errText)
	if strings.Count(errText, "\n") != 1 {
		require.FailNowf(t, "test failure", "stderr has %d lines; want one", strings.Count(errText, "\n"))
	}
	data, err := os.ReadFile(plist)
	require.NoErrorf(t, err, "listener did not install the agent: %v", err)
	args := plistArguments(t, data)
	absolute, _ := filepath.Abs(config)
	require.Truef(t, equalStrings(args[1:], []string{"listen", "--config", absolute, "--menu-bar"}), "installed arguments = %q", args)

	// An installed agent is left as it is, so a second start does not rewrite it.
	noErr(t, os.WriteFile(plist, []byte(strings.Replace(string(data), "<string>listen</string>", "<string>listen</string>\n\t\t<string>--keep</string>", 1)), 0o644))
	marked, _ := os.ReadFile(plist)
	{
		errText := runListenWithHome(t, "--config", config)
		require.Equalf(t, string(""), errText, "installed agent logged %q", errText)
	}
	{
		after, _ := os.ReadFile(plist)
		require.True(t, bytes.Equal(marked, after), "a listener start rewrote an installed agent")
	}
}

func TestListenWithSettingOffLeavesLaunchAgentAlone(t *testing.T) {
	home := withHome(t)
	plist := filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist")
	config := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, WriteSettingsFile(config, DefaultSettings()))
	{
		errText := runListenWithHome(t, "--config", config)
		require.Equalf(t, string(""), errText, "listener with the setting off logged %q", errText)
	}
	{
		_, err := os.Stat(plist)
		require.ErrorIsf(t, err, fs.ErrNotExist, "listener with the setting off wrote the agent: %v", err)
	}

	// Turning the setting off does not remove an installed agent, as upstream.
	{
		_, err := (&loginItemAgent{plistPath: plist, logDir: filepath.Join(home, "logs"), executable: runningExecutable}).Install(config, false)
		require.NoError(t, err)
	}
	{
		errText := runListenWithHome(t, "--config", config)
		require.Equalf(t, string(""), errText, "listener with the setting off logged %q", errText)
	}
	{
		_, err := os.Stat(plist)
		require.NoErrorf(t, err, "listener with the setting off removed the agent: %v", err)
	}
}

func TestListenWithoutConfigNeverInstallsLaunchAgent(t *testing.T) {
	home := withHome(t)
	{
		errText := runListenWithHome(t)
		require.NotContainsf(t, errText, "login item", "listener without --config logged %q", errText)
	}
	{
		_, err := os.Stat(filepath.Join(home, "Library", "LaunchAgents"))
		require.ErrorIsf(t, err, fs.ErrNotExist, "listener without --config wrote LaunchAgents: %v", err)
	}
}

func TestLaunchOnLoginSettingRoundTripsAndIsVersionedOnly(t *testing.T) {
	on, err := DecodeSettings(strings.NewReader(`{"version":1,"launchOnLogin":true}`))
	require.Falsef(t, err != nil || !on.LaunchOnLogin, "decode launchOnLogin true = %+v %v", on.LaunchOnLogin, err)
	def, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.Falsef(t, err != nil || def.LaunchOnLogin, "default launchOnLogin = %v %v; want false", def.LaunchOnLogin, err)
	for _, value := range []string{`"yes"`, `1`, `null`} {
		{
			_, err := DecodeSettings(strings.NewReader(`{"version":1,"launchOnLogin":` + value + `}`))
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), "launchOnLogin"), "launchOnLogin=%s error = %v; want an error naming launchOnLogin", value, err)
		}
	}
	{
		_, err := DecodeSettings(strings.NewReader(`{"launchOnLogin":true,"shortcuts":[]}`))
		require.Error(t, err, "legacy document with launchOnLogin was accepted")
	}
	s := DefaultSettings()
	s.LaunchOnLogin = true
	data, err := EncodeSettings(s)
	require.NoError(t, err)
	require.Containsf(t, string(data), `"launchOnLogin": true`, "encoded settings lack launchOnLogin: %s", data)
	back, err := DecodeSettings(bytes.NewReader(data))
	require.Falsef(t, err != nil || !back.LaunchOnLogin, "round trip = %v %v", back.LaunchOnLogin, err)
}
