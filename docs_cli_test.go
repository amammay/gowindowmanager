package main

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests fail when a documented subcommand, flag or example configuration
// stops working. They only parse arguments and settings; nothing runs.

func readDoc(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// documentedCommands is every command form the usage text and README promise.
var documentedCommands = []string{
	"actions",
	"version",
	"--version",
	"diagnostics export",
	"diagnostics export --since 1h --source menu --outcome skipped",
	"diagnostics export --since=2026-01-02T03:04:05Z",
	"listen",
	"listen --config c.json",
	"listen --menu-bar",
	"listen --menu-bar --config c.json",
	"login-item install",
	"login-item install --config c.json --menu-bar",
	"login-item remove",
	"login-item status",
	"left-half",
	"left-half --config c.json",
	"restore",
	"left",
	"right",
	"maximize",
	"display-1",
	"import-rectangle-config RectangleConfig.json",
	"export-rectangle-config",
	"export-rectangle-config --config c.json",
	"open-url rectangle://execute-action?name=left-half",
	"open-url gowindowmanager://execute-task?name=ignore-app --config c.json",
}

func TestDocumentedCommandsParse(t *testing.T) {
	for _, line := range documentedCommands {
		args := strings.Fields(line)
		{
			_, _, help, err := parseCommand(args)
			assert.Falsef(t, err != nil || help, "%q: help=%v err=%v", line, help, err)
		}
	}
}

func TestUsageListsCommandsAndFlags(t *testing.T) {
	for _, want := range []string{
		"actions", "version", "--version", "diagnostics export", "--since", "--source", "--outcome",
		"listen", "--config", "--menu-bar", "login-item install", "login-item remove|status",
		"<action>", "restore", "import-rectangle-config", "export-rectangle-config", "open-url",
		"execute-action", "execute-task", "help", "-h", "--help",
	} {
		assert.Containsf(t, usage, want, "usage does not mention %q", want)
	}
}

func TestCommandHelpRunsNothing(t *testing.T) {
	for _, line := range documentedCommands {
		command := strings.Fields(line)[0]
		if command == "--version" {
			continue
		}
		for _, args := range [][]string{{command, "--help"}, append(strings.Fields(line), "-h")} {
			{
				_, _, help, err := parseCommand(args)
				assert.Falsef(t, err != nil || !help, "%q: help=%v err=%v", args, help, err)
			}
		}
	}
	for _, args := range [][]string{{"nonsense", "--help"}, {"left-half", "--config", "--help"}} {
		{
			_, _, help, _ := parseCommand(args)
			assert.Falsef(t, help, "%q must not be a help request", args)
		}
	}
}

var (
	inlineCode = regexp.MustCompile("`([^`\n]+)`")
	fencedCode = regexp.MustCompile("(?ms)^```(\\w*)\n(.*?)^```$")
)

// docCommandLines returns the contents of inline code spans and the lines of
// shell blocks, with continuation lines joined.
func docCommandLines(doc string) []string {
	var lines []string
	for _, block := range fencedCode.FindAllStringSubmatch(doc, -1) {
		if block[1] == "sh" || block[1] == "bash" {
			lines = append(lines, strings.Split(strings.ReplaceAll(block[2], "\\\n", " "), "\n")...)
		}
	}
	for _, span := range inlineCode.FindAllStringSubmatch(fencedCode.ReplaceAllString(doc, ""), -1) {
		lines = append(lines, span[1])
	}
	return lines
}

// cliArguments returns the arguments of a documented invocation of this binary,
// or false when line is not one. A bare program name is not an invocation.
func cliArguments(line string) ([]string, bool) {
	line = strings.NewReplacer("[", "", "]", "", "'", "", "<action>", "left-half", "<name>", "left-half", "<command>", "listen").Replace(line)
	fields := strings.Fields(line)
	for len(fields) > 0 && strings.HasPrefix(fields[0], "GOWINDOWMANAGER_") {
		fields = fields[1:]
	}
	if len(fields) < 2 {
		return nil, false
	}
	switch fields[0] {
	case "gowindowmanager", "./gowindowmanager":
		fields = fields[1:]
	case "listen", "login-item", "open-url", "diagnostics":
	default:
		return nil, false
	}
	if i := slices.IndexFunc(fields, func(f string) bool { return f == ">" || strings.HasPrefix(f, "#") }); i >= 0 {
		fields = fields[:i]
	}
	// "login-item remove|status" documents two commands; check the first.
	for i := range fields {
		if !strings.Contains(fields[i], "://") {
			fields[i], _, _ = strings.Cut(fields[i], "|")
		}
	}
	// Prose names a command by its option or subcommand alone: "listen --config",
	// "gowindowmanager open-url".
	if len(fields) == 1 && fields[0] == openURLCommand {
		return nil, false
	}
	if len(fields) > 0 && fields[len(fields)-1] == "--config" {
		fields = append(fields, "c.json")
	}
	return fields, true
}

func TestReadmeCommandsParse(t *testing.T) {
	checked := 0
	for _, path := range []string{"README.md", "docs/release-checklist.md"} {
		for _, line := range docCommandLines(readDoc(t, path)) {
			args, ok := cliArguments(line)
			if !ok {
				continue
			}
			checked++
			if _, _, _, err := parseCommand(args); err != nil {
				assert.Failf(t, "test failure", "%s: %q does not parse: %v", path, line, strings.SplitN(err.Error(), "\n", 2)[0])
			}
		}
	}
	require.GreaterOrEqualf(t, checked, 15, "found only %d documented commands; the extraction is broken", checked)
}

func TestDocumentedScriptFlagsExist(t *testing.T) {
	flag := regexp.MustCompile(`--[a-z][a-z-]*`)
	script := regexp.MustCompile(`scripts/(\w+\.sh)(.*)`)
	checked := 0
	for _, path := range []string{"README.md", "docs/release-checklist.md", "docs/native-validation.md"} {
		for _, line := range docCommandLines(readDoc(t, path)) {
			m := script.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			source := readDoc(t, "scripts/"+m[1])
			for _, f := range flag.FindAllString(m[2], -1) {
				checked++
				if !regexp.MustCompile(`(?m)(^|\| )\s*` + f + `\)`).MatchString(source) {
					assert.Failf(t, "test failure", "%s: scripts/%s has no %s option", path, m[1], f)
				}
			}
		}
	}
	require.GreaterOrEqualf(t, checked, 5, "found only %d documented script flags; the extraction is broken", checked)
}

func TestReadmeExampleConfigsDecode(t *testing.T) {
	checked := 0
	for _, block := range fencedCode.FindAllStringSubmatch(readDoc(t, "README.md"), -1) {
		if block[1] != "json" {
			continue
		}
		checked++
		if _, err := DecodeSettings(strings.NewReader(block[2])); err != nil {
			assert.Failf(t, "test failure", "README example does not decode: %v\n%s", err, block[2])
		}
	}
	require.NotEqual(t, 0, checked, "README has no json examples")
}

func TestReadmeDocumentsEverySettingsKey(t *testing.T) {
	readme := readDoc(t, "README.md")
	document := reflect.TypeOf(settingsDocument{})
	for i := range document.NumField() {
		key, _, _ := strings.Cut(document.Field(i).Tag.Get("json"), ",")
		assert.Falsef(t, key != "" && !strings.Contains(readme, "`"+key+"`") && !strings.Contains(readme, `"`+key+`"`), "README does not document the settings key %q", key)
	}
}
