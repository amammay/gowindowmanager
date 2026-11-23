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
)

// newTestLoginItemAgent returns a LaunchAgent over a temporary directory tree and
// a real executable file, so status can see the program. Nothing outside the
// temporary directory is read or written.
func newTestLoginItemAgent(t *testing.T) (*loginItemAgent, string) {
	t.Helper()
	root := t.TempDir()
	exe := filepath.Join(root, "bin", "rectanglego")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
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
		if err != nil {
			t.Fatalf("plist is not well-formed XML: %v\n%s", err, data)
		}
	}
}

// leftoverLoginItemTemps lists temporary files that an install left in dir.
func leftoverLoginItemTemps(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".*.tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func TestLoginItemPlistLayout(t *testing.T) {
	agent, exe := newTestLoginItemAgent(t)
	path, err := agent.Install("", false)
	if err != nil {
		t.Fatal(err)
	}
	if path != agent.plistPath {
		t.Fatalf("Install returned %q; want %q", path, agent.plistPath)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	requireWellFormedXML(t, data)
	text := string(data)
	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"`,
		"<key>Label</key>\n\t<string>io.github.amammay.rectanglego</string>",
		"<key>ProgramArguments</key>\n\t<array>\n\t\t<string>" + exe + "</string>\n\t\t<string>listen</string>\n\t</array>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>ProcessType</key>\n\t<string>Interactive</string>",
		"<key>StandardOutPath</key>\n\t<string>" + filepath.Join(agent.logDir, loginItemOutLog) + "</string>",
		"<key>StandardErrorPath</key>\n\t<string>" + filepath.Join(agent.logDir, loginItemErrLog) + "</string>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("plist lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "--config") || strings.Contains(text, "--menu-bar") {
		t.Fatalf("plist without options names one:\n%s", text)
	}
}

func TestLoginItemPlistEscapesValues(t *testing.T) {
	program := `/Users/a&b/<tools>/"rect'go"`
	data, err := encodeLoginItemPlist(loginItemLabel, []string{program, "listen", "--config", "/x/y & z.json"}, "/out.log", "/err.log")
	if err != nil {
		t.Fatal(err)
	}
	requireWellFormedXML(t, data)
	text := string(data)
	want := `<string>/Users/a&amp;b/&lt;tools&gt;/&quot;rect&apos;go&quot;</string>`
	if !strings.Contains(text, want) || !strings.Contains(text, "<string>/x/y &amp; z.json</string>") {
		t.Fatalf("values are not escaped:\n%s", text)
	}
	if strings.Contains(text, "a&b") {
		t.Fatalf("a raw ampersand reached the plist:\n%s", text)
	}
	got, err := loginItemProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	if got != program {
		t.Fatalf("decoded program = %q; want the unescaped %q", got, program)
	}
}

func TestLoginItemPlistRejectsValuesXMLCannotCarry(t *testing.T) {
	for _, value := range []string{"bad\x01control", "invalid\xffutf8", "not\uFFFEnoncharacter"} {
		if _, err := encodeLoginItemPlist(loginItemLabel, []string{value}, "/out.log", "/err.log"); err == nil {
			t.Fatalf("encodeLoginItemPlist accepted %q", value)
		}
	}
	// Tab, newline and carriage return are allowed in XML text.
	if _, err := encodeLoginItemPlist(loginItemLabel, []string{"tab\tnl\ncr\r"}, "/out.log", "/err.log"); err != nil {
		t.Fatalf("encodeLoginItemPlist rejected allowed whitespace: %v", err)
	}
}

func TestLoginItemArguments(t *testing.T) {
	exe := "/opt/rectanglego"
	got, err := loginItemArguments(exe, "", false)
	if err != nil || !equalStrings(got, []string{exe, "listen"}) {
		t.Fatalf("no options = %q %v", got, err)
	}
	got, err = loginItemArguments(exe, "", true)
	if err != nil || !equalStrings(got, []string{exe, "listen", "--menu-bar"}) {
		t.Fatalf("menu bar only = %q %v", got, err)
	}
	got, err = loginItemArguments(exe, "settings.json", true)
	if err != nil {
		t.Fatal(err)
	}
	absolute, err := filepath.Abs("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if !equalStrings(got, []string{exe, "listen", "--config", absolute, "--menu-bar"}) {
		t.Fatalf("config and menu bar = %q; want the absolute config path", got)
	}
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
	if err := WriteSettingsFile(config, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Install(config, true); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(agent.plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Install(config, true); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(agent.plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("a second install with the same arguments changed the plist")
	}
	info, err := os.Stat(agent.plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("plist mode = %o; want 644", info.Mode().Perm())
	}
	logInfo, err := os.Stat(agent.logDir)
	if err != nil {
		t.Fatal(err)
	}
	if !logInfo.IsDir() || logInfo.Mode().Perm() != 0o700 {
		t.Fatalf("log directory mode = %v; want a directory with mode 0700", logInfo.Mode())
	}
	if temps := leftoverLoginItemTemps(t, filepath.Dir(agent.plistPath)); len(temps) != 0 {
		t.Fatalf("install left temporary files: %v", temps)
	}
	args := plistArguments(t, second)
	absolute, err := filepath.Abs(config)
	if err != nil {
		t.Fatal(err)
	}
	if !equalStrings(args[2:], []string{"--config", absolute, "--menu-bar"}) {
		t.Fatalf("arguments after listen = %q", args[2:])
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
		if err != nil {
			t.Fatal(err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "key":
				if err := dec.DecodeElement(&key, &el); err != nil {
					t.Fatal(err)
				}
				inArgs = key == "ProgramArguments"
			case "string":
				if inArgs {
					var v string
					if err := dec.DecodeElement(&v, &el); err != nil {
						t.Fatal(err)
					}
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
	if _, err := agent.Install("", false); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(agent.plistPath)
	if _, err := agent.Install("", true); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(agent.plistPath)
	if bytes.Equal(before, after) {
		t.Fatal("a changed --menu-bar did not change the plist")
	}
	if args := plistArguments(t, after); args[len(args)-1] != "--menu-bar" {
		t.Fatalf("arguments = %q; want --menu-bar last", args)
	}
}

func TestLoginItemFailedPublishKeepsPreviousPlist(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	if _, err := agent.Install("", false); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(agent.plistPath)
	if err != nil {
		t.Fatal(err)
	}
	original := renameLoginItemFile
	renameLoginItemFile = func(string, string) error { return errors.New("injected rename failure") }
	t.Cleanup(func() { renameLoginItemFile = original })

	if _, err := agent.Install("", true); err == nil {
		t.Fatal("Install succeeded although the rename failed")
	}
	current, err := os.ReadFile(agent.plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(previous, current) {
		t.Fatal("a failed install changed the published plist")
	}
	if temps := leftoverLoginItemTemps(t, filepath.Dir(agent.plistPath)); len(temps) != 0 {
		t.Fatalf("failed install left temporary files: %v", temps)
	}
}

func TestLoginItemRemove(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	removed, err := agent.Remove()
	if err != nil || removed {
		t.Fatalf("Remove with no plist = %v %v; want false and no error", removed, err)
	}
	if _, err := agent.Install("", false); err != nil {
		t.Fatal(err)
	}
	removed, err = agent.Remove()
	if err != nil || !removed {
		t.Fatalf("Remove = %v %v; want true", removed, err)
	}
	if _, err := os.Stat(agent.plistPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("plist still present after remove: %v", err)
	}
	if removed, err := agent.Remove(); err != nil || removed {
		t.Fatalf("second Remove = %v %v; want false and no error", removed, err)
	}
}

func TestLoginItemStatus(t *testing.T) {
	agent, exe := newTestLoginItemAgent(t)
	status, err := agent.Status()
	if err != nil || status.Plist || status.Installed {
		t.Fatalf("no plist: status=%+v err=%v", status, err)
	}
	if _, err := agent.Install("", false); err != nil {
		t.Fatal(err)
	}
	status, err = agent.Status()
	if err != nil || !status.Installed || !status.Plist || status.Program != exe || status.PlistPath != agent.plistPath {
		t.Fatalf("installed: status=%+v err=%v", status, err)
	}
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	status, err = agent.Status()
	if err != nil || status.Installed || !status.Plist || status.Program != exe {
		t.Fatalf("program missing: status=%+v err=%v; want the plist without an installed agent", status, err)
	}
}

func TestLoginItemStatusRejectsMalformedPlist(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	if err := os.MkdirAll(filepath.Dir(agent.plistPath), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		"<plist><dict><key>Label</key><string>x</string></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><string>not-an-array</string></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><array/></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><array><string></string></array></dict></plist>",
		"<plist><dict><key>ProgramArguments</key><array><string>/a/b</string>",
	} {
		if err := os.WriteFile(agent.plistPath, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := agent.Status(); err == nil {
			t.Fatalf("Status accepted %q", body)
		}
	}
}

func TestDefaultLoginItemAgentUsesHome(t *testing.T) {
	home := withHome(t)
	agent, err := defaultLoginItemAgent()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "Library", "LaunchAgents", "io.github.amammay.rectanglego.plist"); agent.plistPath != want {
		t.Fatalf("plistPath = %q; want %q", agent.plistPath, want)
	}
	if want := filepath.Join(home, "Library", "Logs", "rectanglego"); agent.logDir != want {
		t.Fatalf("logDir = %q; want %q", agent.logDir, want)
	}
}

func TestParseLoginItemArgs(t *testing.T) {
	valid := []struct {
		args []string
		want loginItemArgs
	}{
		{[]string{"login-item", "install"}, loginItemArgs{verb: "install"}},
		{[]string{"login-item", "install", "--menu-bar"}, loginItemArgs{verb: "install", menuBar: true}},
		{[]string{"login-item", "install", "--config", "a.json", "--menu-bar"}, loginItemArgs{verb: "install", configPath: "a.json", menuBar: true}},
		{[]string{"login-item", "install", "--menu-bar", "--config", "a.json"}, loginItemArgs{verb: "install", configPath: "a.json", menuBar: true}},
		{[]string{"login-item", "remove"}, loginItemArgs{verb: "remove"}},
		{[]string{"login-item", "status"}, loginItemArgs{verb: "status"}},
	}
	for _, tc := range valid {
		got, err := parseLoginItemArgs(tc.args)
		if err != nil || got != tc.want {
			t.Fatalf("parseLoginItemArgs(%q) = %+v %v; want %+v", tc.args, got, err, tc.want)
		}
		command, path, help, err := parseCommand(tc.args)
		if err != nil || help || command != loginItemCommand || path != tc.want.configPath {
			t.Fatalf("parseCommand(%q) = %q %q %v %v", tc.args, command, path, help, err)
		}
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
		if _, err := parseLoginItemArgs(args); err == nil {
			t.Fatalf("parseLoginItemArgs(%q) accepted invalid arguments", args)
		}
		if _, _, _, err := parseCommand(args); err == nil {
			t.Fatalf("parseCommand(%q) accepted invalid arguments", args)
		}
	}
}

func TestLoginItemCommandInstallStatusRemove(t *testing.T) {
	home := withHome(t)
	plist := filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist")
	config := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteSettingsFile(config, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	noAction := func(action string, _ SettingsSnapshot) error {
		t.Fatalf("login-item must not run action %q", action)
		return nil
	}
	noListen := func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		t.Fatal("login-item must not start the listener")
		return nil
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := execute(append([]string{loginItemCommand}, args...), &out, io.Discard, noAction, noListen)
		return out.String(), err
	}

	if out, err := run("status"); err != nil || out != "not installed\n" {
		t.Fatalf("status before install = %q %v", out, err)
	}
	if out, err := run("remove"); err != nil || out != "not installed\n" {
		t.Fatalf("remove when absent = %q %v", out, err)
	}
	if out, err := run("install", "--config", config, "--menu-bar"); err != nil || out != "installed: "+plist+"\n" {
		t.Fatalf("install = %q %v", out, err)
	}
	if out, err := run("status"); err != nil || out != "installed: "+plist+"\n" {
		t.Fatalf("status after install = %q %v", out, err)
	}
	data, err := os.ReadFile(plist)
	if err != nil {
		t.Fatal(err)
	}
	if args := plistArguments(t, data); args[len(args)-1] != "--menu-bar" || args[2] != "--config" {
		t.Fatalf("installed arguments = %q", args)
	}
	if out, err := run("remove"); err != nil || out != "removed: "+plist+"\n" {
		t.Fatalf("remove = %q %v", out, err)
	}
	if out, err := run("status"); err != nil || out != "not installed\n" {
		t.Fatalf("status after remove = %q %v", out, err)
	}
	if _, err := os.Stat(plist); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("remove left the plist: %v", err)
	}
}

func TestLoginItemCommandRefusesInvalidConfig(t *testing.T) {
	home := withHome(t)
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := execute([]string{loginItemCommand, "install", "--config", bad}, &out, io.Discard, func(string, SettingsSnapshot) error { return nil }, nil)
	if err == nil {
		t.Fatal("install accepted an invalid config")
	}
	if _, statErr := os.Stat(filepath.Join(home, "Library", "LaunchAgents")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("a refused install wrote LaunchAgents: %v", statErr)
	}
}

func TestLoginItemStatusReportsStaleProgram(t *testing.T) {
	agent, exe := newTestLoginItemAgent(t)
	if _, err := agent.Install("", false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runLoginItemCommand(loginItemArgs{verb: "status"}, agent, &launchAgentBackend{agent: agent}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "not installed\n") || !strings.Contains(out.String(), exe+", which does not exist") {
		t.Fatalf("stale status output = %q", out.String())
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
	if err != nil {
		t.Fatal(err)
	}
	return errOut.String()
}

func TestListenInstallsLaunchAgentWhenSettingIsOn(t *testing.T) {
	home := withHome(t)
	plist := filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist")
	config := filepath.Join(t.TempDir(), "settings.json")
	settings := DefaultSettings()
	settings.LaunchOnLogin = true
	if err := WriteSettingsFile(config, settings); err != nil {
		t.Fatal(err)
	}
	errText := runListenWithHome(t, "--config", config, "--menu-bar")
	if !strings.Contains(errText, "launchOnLogin is on and the login item was missing; installed "+plist) {
		t.Fatalf("stderr = %q; want one install line", errText)
	}
	if strings.Count(errText, "\n") != 1 {
		t.Fatalf("stderr has %d lines; want one", strings.Count(errText, "\n"))
	}
	data, err := os.ReadFile(plist)
	if err != nil {
		t.Fatalf("listener did not install the agent: %v", err)
	}
	args := plistArguments(t, data)
	absolute, _ := filepath.Abs(config)
	if !equalStrings(args[1:], []string{"listen", "--config", absolute, "--menu-bar"}) {
		t.Fatalf("installed arguments = %q", args)
	}

	// An installed agent is left as it is, so a second start does not rewrite it.
	if err := os.WriteFile(plist, []byte(strings.Replace(string(data), "<string>listen</string>", "<string>listen</string>\n\t\t<string>--keep</string>", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	marked, _ := os.ReadFile(plist)
	if errText := runListenWithHome(t, "--config", config); errText != "" {
		t.Fatalf("installed agent logged %q", errText)
	}
	if after, _ := os.ReadFile(plist); !bytes.Equal(marked, after) {
		t.Fatal("a listener start rewrote an installed agent")
	}
}

func TestListenWithSettingOffLeavesLaunchAgentAlone(t *testing.T) {
	home := withHome(t)
	plist := filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist")
	config := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteSettingsFile(config, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	if errText := runListenWithHome(t, "--config", config); errText != "" {
		t.Fatalf("listener with the setting off logged %q", errText)
	}
	if _, err := os.Stat(plist); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("listener with the setting off wrote the agent: %v", err)
	}

	// Turning the setting off does not remove an installed agent, as upstream.
	if _, err := (&loginItemAgent{plistPath: plist, logDir: filepath.Join(home, "logs"), executable: runningExecutable}).Install(config, false); err != nil {
		t.Fatal(err)
	}
	if errText := runListenWithHome(t, "--config", config); errText != "" {
		t.Fatalf("listener with the setting off logged %q", errText)
	}
	if _, err := os.Stat(plist); err != nil {
		t.Fatalf("listener with the setting off removed the agent: %v", err)
	}
}

func TestListenWithoutConfigNeverInstallsLaunchAgent(t *testing.T) {
	home := withHome(t)
	if errText := runListenWithHome(t); strings.Contains(errText, "login item") {
		t.Fatalf("listener without --config logged %q", errText)
	}
	if _, err := os.Stat(filepath.Join(home, "Library", "LaunchAgents")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("listener without --config wrote LaunchAgents: %v", err)
	}
}

func TestLaunchOnLoginSettingRoundTripsAndIsVersionedOnly(t *testing.T) {
	on, err := DecodeSettings(strings.NewReader(`{"version":1,"launchOnLogin":true}`))
	if err != nil || !on.LaunchOnLogin {
		t.Fatalf("decode launchOnLogin true = %+v %v", on.LaunchOnLogin, err)
	}
	def, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil || def.LaunchOnLogin {
		t.Fatalf("default launchOnLogin = %v %v; want false", def.LaunchOnLogin, err)
	}
	for _, value := range []string{`"yes"`, `1`, `null`} {
		if _, err := DecodeSettings(strings.NewReader(`{"version":1,"launchOnLogin":` + value + `}`)); err == nil || !strings.Contains(err.Error(), "launchOnLogin") {
			t.Fatalf("launchOnLogin=%s error = %v; want an error naming launchOnLogin", value, err)
		}
	}
	if _, err := DecodeSettings(strings.NewReader(`{"launchOnLogin":true,"shortcuts":[]}`)); err == nil {
		t.Fatal("legacy document with launchOnLogin was accepted")
	}
	s := DefaultSettings()
	s.LaunchOnLogin = true
	data, err := EncodeSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"launchOnLogin": true`) {
		t.Fatalf("encoded settings lack launchOnLogin: %s", data)
	}
	back, err := DecodeSettings(bytes.NewReader(data))
	if err != nil || !back.LaunchOnLogin {
		t.Fatalf("round trip = %v %v", back.LaunchOnLogin, err)
	}
}
