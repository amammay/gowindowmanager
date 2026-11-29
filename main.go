package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
)

const usage = `gowindowmanager <action>

Place the frontmost application's focused window using a static layout action.
  actions    List the supported actions (restore works only inside a running listener)
  version    Print the version of this build (also --version)
  diagnostics export [--since 1h|RFC3339] [--source S] [--outcome O]  Print retained diagnostic records as JSON Lines
  listen [--config file.json] [--menu-bar]  Register global shortcuts and wait in the foreground; --menu-bar adds a menu bar status item. A second listen asks the running one to open its menu or settings
  login-item install [--config file.json] [--menu-bar]  Start the listener at login: register the app bundle with SMAppService, or write a per-user LaunchAgent for a plain binary (the options apply to the LaunchAgent only)
  login-item remove|status  Disable the login item, or print whether it is installed (status is read-only)
  <action> [--config file.json]  Run one action with optional settings
  import-rectangle-config <file>  Print settings converted from a Rectangle RectangleConfig.json export (read-only)
  export-rectangle-config [--config file.json]  Print settings as a Rectangle RectangleConfig.json document (read-only)
  open-url <url> [--config file.json]  Run one action named by a rectangle://execute-action?name=<action> URL (one-shot; no session history), or apply a rectangle://execute-task?name=ignore-app|unignore-app&app-bundle-id=<id> URL to the disabledApps list in --config, which it requires (the frontmost app when app-bundle-id is omitted; send SIGHUP to a running listener to apply). gowindowmanager:// URLs work the same way
  help       Print this text (also -h, --help, and <command> --help)

Default shortcuts (Control+Option): Left, Right, Return.
Use kebab-case action names such as left-half, top-left-third, or next-display.
Exit status: 0 success, 2 failure or invalid arguments, 3 action skipped, 4 Accessibility not granted, 5 window constrained.
`

// isHelpArgument reports whether arg asks for the usage text.
func isHelpArgument(arg string) bool { return arg == "-h" || arg == "--help" }

// listenFunc runs a loaded listener until ctx ends.
type listenFunc func(ctx context.Context, config listenerConfig, reload *listenerReload, options listenOptions, report func(error)) error

// commandCall is what a subcommand's handler runs with.
type commandCall struct {
	args []string
	// configPath is what the command's parse returned: the --config file, or the
	// file import-rectangle-config reads.
	configPath string
	out        io.Writer
	errOut     io.Writer
	action     func(string, SettingsSnapshot) error
	listen     listenFunc
	report     func(error)
	outcome    *placementOutcome
}

// subcommand is one named command. Any other first argument is an action.
type subcommand struct {
	name string
	// parse validates args, whose first element names the command, and returns the
	// file the command reads, if any.
	parse func(args []string) (configPath string, err error)
	run   func(call commandCall) error
}

var subcommands = []subcommand{
	{"actions", parseBareCommand, runActionsCommand},
	{versionCommand, parseBareCommand, runVersionCommand},
	{diagnosticsCommand, parseDiagnosticsCommand, runDiagnosticsCommand},
	{importRectangleConfigCommand, parseImportRectangleConfigCommand, runImportRectangleConfigCommand},
	{exportRectangleConfigCommand, parseExportRectangleConfigCommand, runExportRectangleConfigCommand},
	{openURLCommand, parseOpenURLCommand, runOpenURLCommand},
	{loginItemCommand, parseLoginItemCommand, runLoginItemCLI},
	{"listen", parseListenCommand, runListenCommand},
}

func lookupSubcommand(name string) (subcommand, bool) {
	i := slices.IndexFunc(subcommands, func(c subcommand) bool { return c.name == name })
	if i < 0 {
		return subcommand{}, false
	}
	return subcommands[i], true
}

func invalidArguments() error { return fmt.Errorf("invalid arguments\n%s", usage) }

// parseBareCommand accepts a command that takes no arguments.
func parseBareCommand(args []string) (string, error) {
	if len(args) != 1 {
		return "", invalidArguments()
	}
	return "", nil
}

// isCommandHelp reports whether args ask for help on a known command: a final -h
// or --help that is not the value of an option. Nothing else of the command runs.
func isCommandHelp(args []string) bool {
	if len(args) < 2 || !isHelpArgument(args[len(args)-1]) {
		return false
	}
	switch args[len(args)-2] {
	case "--config", "--since", "--source", "--outcome":
		return false
	}
	if _, ok := lookupSubcommand(args[0]); ok {
		return true
	}
	return args[0] == "restore" || IsAction(args[0])
}

func parseCommand(args []string) (string, string, bool, error) {
	if len(args) == 0 || isHelpArgument(args[0]) || args[0] == "help" || isCommandHelp(args) {
		return "", "", true, nil
	}
	name := args[0]
	if name == "--version" {
		name = versionCommand
	}
	parse := parseActionCommand
	if command, ok := lookupSubcommand(name); ok {
		parse = command.parse
	}
	configPath, err := parse(args)
	if err != nil {
		return "", "", false, err
	}
	return name, configPath, false, nil
}

func execute(args []string, out, errOut io.Writer, action func(string, SettingsSnapshot) error, listen listenFunc) error {
	return executeWithDiagnostics(args, out, errOut, action, listen, diagnosticReporter(errOut, false), nil)
}

func executeWithDiagnostics(args []string, out, errOut io.Writer, action func(string, SettingsSnapshot) error, listen listenFunc, report func(error), outcome *placementOutcome) error {
	name, configPath, help, err := parseCommand(args)
	if err != nil {
		return &classifiedDiagnosticError{diagnosticInvalidArguments, err}
	}
	if help {
		fmt.Fprint(out, usage)
		return nil
	}
	call := commandCall{args: args, configPath: configPath, out: out, errOut: errOut, action: action, listen: listen, report: report, outcome: outcome}
	if command, ok := lookupSubcommand(name); ok {
		return command.run(call)
	}
	return runActionCommand(name, call)
}

// commandDiagnostics is where a run's errors and placement outcomes go, as the
// GOWINDOWMANAGER_DIAGNOSTICS variables select.
type commandDiagnostics struct {
	structured bool
	// capture retains diagnostic records; export runs never do.
	capture bool
	report  func(error)
	// structuredOutput takes the JSON records, and textDiagnostics the log lines.
	structuredOutput io.Writer
	textDiagnostics  io.Writer
}

func newCommandDiagnostics(args []string) commandDiagnostics {
	structured := os.Getenv("GOWINDOWMANAGER_DIAGNOSTICS") == "json"
	report := diagnosticReporter(os.Stderr, structured)
	// Export failures are reported normally and never become retained records.
	capture := os.Getenv("GOWINDOWMANAGER_DIAGNOSTICS_CAPTURE") == "1" &&
		(len(args) < 2 || args[1] != diagnosticsCommand)
	var structuredOutput io.Writer = os.Stderr
	if capture {
		if !structured {
			structuredOutput = io.Discard
		}
		structuredOutput = diagnosticCapture{out: structuredOutput}
		jsonReport := diagnosticReporter(structuredOutput, true)
		humanReport := report
		report = func(err error) {
			jsonReport(err)
			if !structured {
				humanReport(err)
			}
		}
	}
	var textDiagnostics io.Writer = os.Stderr
	if structured {
		textDiagnostics = io.Discard
	}
	return commandDiagnostics{structured, capture, report, structuredOutput, textDiagnostics}
}

func main() {
	diag := newCommandDiagnostics(os.Args)
	args, err := bundleLaunchArgs(os.Args[1:], runningExecutablePath(), os.UserHomeDir)
	if err != nil {
		diag.report(err)
		os.Exit(2)
	}
	var outcome *placementOutcome
	var listenerOutcomes io.Writer
	if diag.structured || diag.capture {
		outcome = newPlacementOutcome("one_shot")
		listenerOutcomes = diag.structuredOutput
	}
	action := func(name string, settings SettingsSnapshot) error { return performAction(name, settings, outcome) }
	listen := newListener(diag.textDiagnostics, listenerOutcomes)
	err = executeWithDiagnostics(args, os.Stdout, diag.textDiagnostics, action, listen, diag.report, outcome)
	reportCommandResult(diag.structuredOutput, diag.report, outcome, err)
	if diag.capture && !diag.structured && outcome != nil && outcome.Action != "" && err != nil {
		diagnosticReporter(os.Stderr, false)(err)
	}
	if err != nil {
		os.Exit(exitCodeFor(err))
	}
}
