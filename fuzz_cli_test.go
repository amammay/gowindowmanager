package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Fuzz targets for the command line, the diagnostics export and the LaunchAgent
// reader. They call parsers only: no command is executed.

// fuzzArgs splits a fuzz input into arguments. A newline separates them.
func fuzzArgs(joined string) []string {
	if joined == "" {
		return nil
	}
	return strings.Split(joined, "\n")
}

// FuzzParseCommand checks the CLI argument parser and the per-command parsers it
// hands over to.
func FuzzParseCommand(f *testing.F) {
	for _, seed := range []string{
		"", "help", "--help", "version", "--version", "actions", "restore", "left-half",
		"left-half\n--config\nsettings.json", "restore\n--config\n-h", "left-half\n--help", "bogus\n-h",
		"listen", "listen\n--menu-bar\n--config\na.json", "listen\n--config\n--menu-bar", "listen\n--help",
		"login-item\ninstall\n--config\na.json\n--menu-bar", "login-item\nremove", "login-item\nstatus\n--menu-bar",
		"diagnostics\nexport", "diagnostics\nexport\n--since\n1h\n--source=url\n--outcome\nfailed", "diagnostics\nexport\n--source\n-h",
		"import-rectangle-config\nRectangleConfig.json", "import-rectangle-config\n-h",
		"export-rectangle-config", "export-rectangle-config\n--config\na.json",
		"open-url\nrectangle://execute-action?name=maximize", "open-url\nx\n--config\na.json", "open-url\n--config",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, joined string) {
		args := fuzzArgs(joined)
		command, configPath, help, err := parseCommand(args)
		if err != nil {
			if command != "" || configPath != "" || help {
				t.Fatalf("rejected %q returned %q %q %v", args, command, configPath, help)
			}
			require.NotEmpty(t, err.Error(), "empty error")
			return
		}
		if help {
			if command != "" || configPath != "" {
				t.Fatalf("help for %q also returned %q %q", args, command, configPath)
			}
			return
		}
		// Every argument is accounted for: the command word is the first one.
		if len(args) == 0 || args[0] != command && !(args[0] == "--version" && command == versionCommand) {
			t.Fatalf("%q parsed as %q", args, command)
		}
		for i, arg := range args {
			if arg == "--config" && command != diagnosticsCommand {
				if i+1 >= len(args) || configPath == "" || args[i+1] != configPath && command != importRectangleConfigCommand {
					t.Fatalf("%q: config %q does not follow --config", args, configPath)
				}
			}
		}
		// The parsers that execute calls again must agree with this result.
		switch command {
		case "listen":
			path, _, err := parseListenArgs(args)
			if err != nil || path != configPath {
				t.Fatalf("listen %q: %q %v", args, path, err)
			}
		case loginItemCommand:
			parsed, err := parseLoginItemArgs(args)
			if err != nil || parsed.configPath != configPath {
				t.Fatalf("login-item %q: %+v %v", args, parsed, err)
			}
		case openURLCommand:
			raw, path, err := parseOpenURLArgs(args)
			if err != nil || path != configPath || raw != args[1] {
				t.Fatalf("open-url %q: %q %q %v", args, raw, path, err)
			}
		case diagnosticsCommand:
			{
				_, err := parseExportFilter(args[2:], outcomeClock())
				require.NoErrorf(t, err, "diagnostics %q: %v", args, err)
			}
		case "restore":
		default:
			if command != "actions" && command != versionCommand && command != importRectangleConfigCommand && command != exportRectangleConfigCommand && !IsAction(command) {
				t.Fatalf("%q parsed as unknown command %q", args, command)
			}
		}
	})
}

// FuzzExportFilter checks the diagnostics export options, then applies the
// parsed filter to arbitrary retained records.
func FuzzExportFilter(f *testing.F) {
	records := []byte(`{"time":"2026-01-02T03:04:05Z","source":"url","status":"failed"}` + "\n" +
		`{"time":"2026-01-02T03:04:05.5+01:00","source":"one_shot","status":"applied"}` + "\n" + "not json\n{}\nnull\n")
	for _, seed := range []string{
		"", "--since\n1h", "--since=2026-01-01T00:00:00Z", "--since\n0001-01-01T00:00:00Z", "--since=-1h", "--since=0",
		"--since\n2562047h47m16.854775807s", "--source\nurl\n--outcome=failed", "--source=", "--outcome", "--nope=1",
		"--source=a=b", "--since\n1h\n--since\nbad",
	} {
		f.Add(seed, records)
	}
	now := time.Date(2026, 1, 2, 4, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, joined string, data []byte) {
		args := fuzzArgs(joined)
		filter, err := parseExportFilter(args, now)
		if err != nil {
			return
		}
		// Accepted options always filter: no option is silently dropped.
		if filter.active() != (len(args) > 0) {
			t.Fatalf("%q gave filter %+v, active %v", args, filter, filter.active())
		}
		if !filter.since.IsZero() && filter.since.After(now) {
			// Only an explicit time may lie in the future.
			require.Containsf(t, joined, "T", "duration in %q gave a future since %v", args, filter.since)
		}
		got := filterDiagnostics(data, filter)
		require.LessOrEqualf(t, len(got), len(data), "filtering grew the records")
		{
			again := filterDiagnostics(got, filter)
			require.Truef(t, bytes.Equal(got, again), "filtering is not idempotent: %q then %q", got, again)
		}
		rest := data
		for _, line := range bytes.SplitAfter(got, []byte{'\n'}) {
			i := bytes.Index(rest, line)
			require.GreaterOrEqualf(t, i, 0, "output line %q is not an input line in order", line)
			rest = rest[i+len(line):]
		}
	})
}

// FuzzLoginItemPlist reads a LaunchAgent property list from bytes, and writes one
// back to check that the program survives. No file is read or written.
func FuzzLoginItemPlist(f *testing.F) {
	for _, program := range []string{"/usr/local/bin/gowindowmanager", "/tmp/a & <b> \"c\" 'd'", " padded\t", "line\r\nbreak"} {
		data, err := encodeLoginItemPlist("com.example.label", []string{program, "listen"}, "/tmp/out", "/tmp/err")
		require.NoError(f, err)
		f.Add(data, program)
	}
	f.Add([]byte(`<plist><dict><key>ProgramArguments</key><array><string></string></array></dict></plist>`), "")
	f.Add([]byte(`<key>ProgramArguments</key><array><string>a</string>`), "\x00")
	f.Fuzz(func(t *testing.T, data []byte, program string) {
		{
			got, err := loginItemProgram(data)
			require.Equalf(t, err != nil, got == "", "program %q with error %v", got, err)
		}
		written, err := encodeLoginItemPlist("com.example.label", []string{program}, "/tmp/out", "/tmp/err")
		if err != nil || program == "" {
			return
		}
		{
			got, err := loginItemProgram(written)
			if err != nil || got != program {
				t.Fatalf("program %q read back as %q, %v", program, got, err)
			}
		}
	})
}
