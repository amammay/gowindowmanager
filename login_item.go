package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Launch at login (upstream's launchOnLogin). The app bundle
// (GoWindowManager.app, scripts/build_app.sh) registers its main app with
// SMAppService.mainApp, as upstream does; the backend is chosen in
// login_item_backend.go. A plain binary, which has no bundle, uses a per-user
// LaunchAgent: a property list in ~/Library/LaunchAgents that launchd loads at the
// next login. It runs the listener with the same arguments as the command that
// installed it. Installing writes the file only and does not bootstrap it, so no
// second listener starts now; quitting the running listener is the way to stop
// the agent's instance until the next login. Removing deletes the file, and an
// agent already loaded stays until logout. launchctl is never run. The LaunchAgent
// is never removed automatically when the SMAppService login item is in use; the
// status command reports it, and it is deleted by hand.

// loginItemLabel is the launchd label of the LaunchAgent.
const loginItemLabel = "io.github.amammay.gowindowmanager"

// loginItemLogFiles are the names of the listener's standard output and error
// logs, inside the log directory under ~/Library/Logs/gowindowmanager.
const (
	loginItemLogDirName = "gowindowmanager"
	loginItemOutLog     = "listener.out.log"
	loginItemErrLog     = "listener.err.log"
)

// loginItemCommand is the login-item subcommand name.
const loginItemCommand = "login-item"

// renameLoginItemFile is the rename that publishes a LaunchAgent file. It is a
// variable so tests can force the failure path.
var renameLoginItemFile = os.Rename

// loginItemAgent reads and writes the LaunchAgent for one user. Tests build it
// over temporary directories and a fake executable.
type loginItemAgent struct {
	// plistPath is the LaunchAgent property list.
	plistPath string
	// logDir receives the listener's standard output and error.
	logDir string
	// executable returns the absolute path of the running binary, with symbolic
	// links resolved.
	executable func() (string, error)
}

// loginItemStatus is what Status found. Installed is true when the property
// list exists and the program it runs exists.
type loginItemStatus struct {
	PlistPath string
	// Plist is true when the property list exists.
	Plist bool
	// Program is ProgramArguments[0] of the property list when Plist is true.
	Program   string
	Installed bool
}

// defaultLoginItemAgent returns the LaunchAgent of the current user, under the
// home directory.
func defaultLoginItemAgent() (*loginItemAgent, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("launch at login: find home directory: %w", err)
	}
	return &loginItemAgent{
		plistPath:  filepath.Join(home, "Library", "LaunchAgents", loginItemLabel+".plist"),
		logDir:     filepath.Join(home, "Library", "Logs", loginItemLogDirName),
		executable: runningExecutable,
	}, nil
}

// runningExecutable returns the absolute path of this binary with symbolic links
// resolved, so the agent keeps working when the binary is reached through a link.
func runningExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find running binary: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve running binary: %w", err)
	}
	return filepath.Abs(resolved)
}

// loginItemArguments returns ProgramArguments: the binary, listen, --config with
// the absolute configuration path when configPath is set, and --menu-bar when the
// listener is to run with the menu bar item.
func loginItemArguments(executable, configPath string, menuBar bool) ([]string, error) {
	args := []string{executable, "listen"}
	if configPath != "" {
		absolute, err := filepath.Abs(configPath)
		if err != nil {
			return nil, fmt.Errorf("resolve config path: %w", err)
		}
		args = append(args, "--config", absolute)
	}
	if menuBar {
		args = append(args, menuBarFlag)
	}
	return args, nil
}

// Install writes the LaunchAgent for a listener started with configPath (empty
// when there is none) and menuBar. It creates the log directory with mode 0700,
// and replaces the property list atomically. It returns the property list path.
// Installing again with the same arguments leaves the file as it is.
func (a *loginItemAgent) Install(configPath string, menuBar bool) (string, error) {
	executable, err := a.executable()
	if err != nil {
		return "", fmt.Errorf("launch at login: %w", err)
	}
	args, err := loginItemArguments(executable, configPath, menuBar)
	if err != nil {
		return "", fmt.Errorf("launch at login: %w", err)
	}
	data, err := encodeLoginItemPlist(loginItemLabel, args, filepath.Join(a.logDir, loginItemOutLog), filepath.Join(a.logDir, loginItemErrLog))
	if err != nil {
		return "", fmt.Errorf("launch at login: %w", err)
	}
	if err := os.MkdirAll(a.logDir, 0o700); err != nil {
		return "", fmt.Errorf("launch at login: create log directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(a.plistPath), 0o755); err != nil {
		return "", fmt.Errorf("launch at login: create LaunchAgents directory: %w", err)
	}
	if err := writeLoginItemFile(a.plistPath, data); err != nil {
		return "", fmt.Errorf("launch at login: %w", err)
	}
	return a.plistPath, nil
}

// Remove deletes the property list. It reports false, and no error, when there
// is no property list to delete.
func (a *loginItemAgent) Remove() (bool, error) {
	err := os.Remove(a.plistPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("launch at login: remove %s: %w", a.plistPath, err)
	}
	return true, nil
}

// Status reports whether the LaunchAgent is installed. A property list that
// exists but does not name an existing program is not installed. An unreadable or
// malformed property list is an error.
func (a *loginItemAgent) Status() (loginItemStatus, error) {
	status := loginItemStatus{PlistPath: a.plistPath}
	data, err := os.ReadFile(a.plistPath)
	if errors.Is(err, fs.ErrNotExist) {
		return status, nil
	}
	if err != nil {
		return status, fmt.Errorf("launch at login: read %s: %w", a.plistPath, err)
	}
	status.Plist = true
	program, err := loginItemProgram(data)
	if err != nil {
		return status, fmt.Errorf("launch at login: read %s: %w", a.plistPath, err)
	}
	status.Program = program
	_, err = os.Stat(program)
	switch {
	case err == nil:
		status.Installed = true
	case errors.Is(err, fs.ErrNotExist):
	default:
		return status, fmt.Errorf("launch at login: check %s: %w", program, err)
	}
	return status, nil
}

// writeLoginItemFile replaces path with data through a temporary file in the same
// directory: the data is synced, the file is given mode 0644, and it is renamed
// over path, so a reader sees either the old or the new file. A file that already
// holds data is left alone.
func writeLoginItemFile(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	name := tmp.Name()
	published := false
	defer func() {
		if !published {
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("set mode of %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", name, err)
	}
	if err := renameLoginItemFile(name, path); err != nil {
		return fmt.Errorf("publish %s: %w", path, err)
	}
	published = true
	syncSettingsDir(dir)
	return nil
}

// encodeLoginItemPlist returns the LaunchAgent property list as XML. Values are
// escaped for XML text; a value with a character XML 1.0 cannot carry, or with
// invalid UTF-8, is an error rather than being altered.
func encodeLoginItemPlist(label string, programArguments []string, stdoutPath, stderrPath string) ([]byte, error) {
	w := &plistWriter{}
	w.raw(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	w.raw(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	w.raw(`<plist version="1.0">` + "\n")
	w.raw("<dict>\n")
	w.keyString("Label", label)
	w.keyArray("ProgramArguments", programArguments)
	w.keyTrue("RunAtLoad")
	w.keyString("ProcessType", "Interactive")
	w.keyString("StandardOutPath", stdoutPath)
	w.keyString("StandardErrorPath", stderrPath)
	w.raw("</dict>\n")
	w.raw("</plist>\n")
	if w.err != nil {
		return nil, w.err
	}
	return w.buf.Bytes(), nil
}

// plistWriter writes the property list in Apple's layout: each key at one tab,
// its value at one tab, and array items at two. The first error is kept, and
// later writes do nothing.
type plistWriter struct {
	buf bytes.Buffer
	err error
}

// raw writes s as it is. It is used for markup that holds no values.
func (w *plistWriter) raw(s string) {
	if w.err == nil {
		w.buf.WriteString(s)
	}
}

// text escapes value, or records an error when XML cannot carry it.
func (w *plistWriter) text(value string) string {
	if w.err != nil {
		return ""
	}
	escaped, err := xmlText(value)
	if err != nil {
		w.err = err
	}
	return escaped
}

func (w *plistWriter) keyString(name, value string) {
	w.raw("\t<key>" + w.text(name) + "</key>\n")
	w.raw("\t<string>" + w.text(value) + "</string>\n")
}

func (w *plistWriter) keyTrue(name string) {
	w.raw("\t<key>" + w.text(name) + "</key>\n")
	w.raw("\t<true/>\n")
}

func (w *plistWriter) keyArray(name string, values []string) {
	w.raw("\t<key>" + w.text(name) + "</key>\n")
	w.raw("\t<array>\n")
	for _, value := range values {
		w.raw("\t\t<string>" + w.text(value) + "</string>\n")
	}
	w.raw("\t</array>\n")
}

// xmlText escapes s for use as XML character data. It rejects invalid UTF-8 and
// the control characters XML 1.0 does not allow, apart from tab, newline and
// carriage return.
func xmlText(s string) (string, error) {
	if !utf8.ValidString(s) {
		return "", fmt.Errorf("plist value %q is not valid UTF-8", s)
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\'':
			b.WriteString("&apos;")
		case r == '\r':
			// A literal carriage return is read back as a line feed.
			b.WriteString("&#xD;")
		case r == '\t' || r == '\n':
			b.WriteRune(r)
		case r < 0x20, r == 0xFFFE, r == 0xFFFF, r >= 0xD800 && r <= 0xDFFF:
			return "", fmt.Errorf("plist value contains character U+%04X, which XML cannot carry", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

// loginItemProgram returns ProgramArguments[0] of a property list written by
// encodeLoginItemPlist, or of any property list with the same layout.
func loginItemProgram(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return "", errors.New("ProgramArguments not found")
		}
		if err != nil {
			return "", err
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "key" {
			continue
		}
		var key string
		if err := dec.DecodeElement(&key, &start); err != nil {
			return "", err
		}
		if key != "ProgramArguments" {
			continue
		}
		if _, err := expectPlistStart(dec, "array"); err != nil {
			return "", err
		}
		arg, err := expectPlistStart(dec, "string")
		if err != nil {
			return "", err
		}
		var program string
		if err := dec.DecodeElement(&program, &arg); err != nil {
			return "", err
		}
		if program == "" {
			return "", errors.New("ProgramArguments[0] is empty")
		}
		// The rest of the document must be well-formed too, so a truncated file is
		// not read as installed.
		for {
			_, err := dec.Token()
			if errors.Is(err, io.EOF) {
				return program, nil
			}
			if err != nil {
				return "", err
			}
		}
	}
}

// expectPlistStart reads the next element, which must start with name, and
// returns its start element.
func expectPlistStart(dec *xml.Decoder, name string) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		switch t := tok.(type) {
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return xml.StartElement{}, fmt.Errorf("expected <%s>, found text", name)
			}
		case xml.StartElement:
			if t.Name.Local != name {
				return xml.StartElement{}, fmt.Errorf("expected <%s>, found <%s>", name, t.Name.Local)
			}
			return t, nil
		default:
			return xml.StartElement{}, fmt.Errorf("expected <%s>", name)
		}
	}
}

// runLoginItemCommand runs login-item install, remove or status through backend
// and prints the result to out. agent is the LaunchAgent for this user, which
// status also reads so it can report a leftover agent when backend is
// SMAppService. Install checks that a --config file loads, so the login item
// never points at a file the listener cannot start with.
func runLoginItemCommand(args loginItemArgs, agent *loginItemAgent, backend launchAtLoginBackend, out io.Writer) error {
	switch args.verb {
	case "install":
		if args.configPath != "" {
			if _, err := loadListenerConfig(args.configPath); err != nil {
				return err
			}
		}
		desc, err := backend.Enable(args.configPath, args.menuBar)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "installed: %s\n", desc)
	case "remove":
		removed, err := backend.Disable()
		if err != nil {
			return err
		}
		if !removed {
			fmt.Fprintln(out, "not installed")
			return nil
		}
		fmt.Fprintf(out, "removed: %s\n", loginItemTarget(backend))
	case "status":
		return runLoginItemStatus(agent, backend, out)
	}
	return nil
}

// runLoginItemStatus prints whether the login item is installed. With the
// LaunchAgent it also reports a property list that names a missing program. With
// SMAppService it reports a pending approval, and a leftover LaunchAgent, which
// nothing removes automatically.
func runLoginItemStatus(agent *loginItemAgent, backend launchAtLoginBackend, out io.Writer) error {
	status, err := agent.Status()
	if err != nil {
		return err
	}
	if _, ok := backend.(*launchAgentBackend); ok {
		if status.Installed {
			fmt.Fprintf(out, "installed: %s\n", status.PlistPath)
			return nil
		}
		fmt.Fprintln(out, "not installed")
		if status.Plist {
			fmt.Fprintf(out, "%s runs %s, which does not exist; run login-item install to replace it\n", status.PlistPath, status.Program)
		}
		return nil
	}
	enabled, err := backend.Enabled()
	if err != nil {
		return err
	}
	if enabled {
		fmt.Fprintf(out, "installed: %s\n", backend.Describe())
	} else {
		fmt.Fprintln(out, "not installed")
		if smApp, ok := backend.(*smAppServiceBackend); ok {
			if statusValue, _ := smApp.status(); statusValue == smAppServiceRequiresApprove {
				fmt.Fprintf(out, "%s\n", smAppServiceApprovalNote)
			}
		}
	}
	if status.Plist {
		fmt.Fprintf(out, "a LaunchAgent also exists at %s, which runs %s at login; it is not removed with the login item, so delete that file by hand if you do not want both\n", status.PlistPath, status.Program)
	}
	return nil
}

// loginItemTarget names the login item for remove output: the property list path
// for the LaunchAgent, as login-item has always printed it, or the backend's
// description.
func loginItemTarget(backend launchAtLoginBackend) string {
	if agent, ok := backend.(*launchAgentBackend); ok {
		return agent.agent.plistPath
	}
	return backend.Describe()
}

// loginItemArgs is a parsed login-item command.
type loginItemArgs struct {
	verb       string
	configPath string
	menuBar    bool
}

// parseLoginItemArgs reads login-item install|remove|status. install takes
// --config file.json and --menu-bar, each at most once, in either order. remove
// and status take no options. args[0] is login-item.
func parseLoginItemArgs(args []string) (loginItemArgs, error) {
	invalid := fmt.Errorf("invalid arguments\n%s", usage)
	if len(args) < 2 || args[0] != loginItemCommand {
		return loginItemArgs{}, invalid
	}
	parsed := loginItemArgs{verb: args[1]}
	if parsed.verb != "install" && parsed.verb != "remove" && parsed.verb != "status" {
		return loginItemArgs{}, invalid
	}
	var configSet bool
	for i := 2; i < len(args); i++ {
		switch args[i] {
		case "--config":
			if configSet || i+1 >= len(args) || args[i+1] == "" || args[i+1] == menuBarFlag {
				return loginItemArgs{}, invalid
			}
			parsed.configPath, configSet = args[i+1], true
			i++
		case menuBarFlag:
			if parsed.menuBar {
				return loginItemArgs{}, invalid
			}
			parsed.menuBar = true
		default:
			return loginItemArgs{}, invalid
		}
	}
	if parsed.verb != "install" && (configSet || parsed.menuBar) {
		return loginItemArgs{}, invalid
	}
	return parsed, nil
}

// ensureLaunchAtLogin is the listener's start-up step for launchOnLogin, as
// upstream's checkLaunchOnLogin does: when the setting is on and the login item is
// not enabled, it enables the backend for this listener's arguments, and it logs a
// success notice to errOut. It never disables the login item when the setting is
// off. It needs --config, since the LaunchAgent must name the file. It reports
// failures and continues starting the listener.
func ensureLaunchAtLogin(backend launchAtLoginBackend, configPath string, menuBar bool, config listenerConfig, errOut io.Writer, report func(error)) {
	if !config.LaunchOnLogin || configPath == "" {
		return
	}
	enabled, err := backend.Enabled()
	if err != nil {
		report(err)
		return
	}
	if enabled {
		return
	}
	desc, err := backend.Enable(configPath, menuBar)
	if err != nil {
		report(err)
		return
	}
	fmt.Fprintf(errOut, "gowindowmanager: launchOnLogin is on and the login item was missing; installed %s\n", desc)
}
