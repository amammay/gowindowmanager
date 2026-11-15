package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

const usage = `rectanglego <action>

Place the frontmost application's focused window using a static layout action.
  actions    List the supported actions
  listen [--config file.json]  Register global shortcuts and wait in the foreground

Default shortcuts (Control+Option): Left, Right, Return.
Use kebab-case action names such as left-half, top-left-third, or next-display.
`

func parseCommand(args []string) (string, string, bool, error) {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		return "", "", true, nil
	}
	if args[0] == "listen" {
		if len(args) == 1 {
			return "listen", "", false, nil
		}
		if len(args) == 3 && args[1] == "--config" && args[2] != "" {
			return "listen", args[2], false, nil
		}
		return "", "", false, fmt.Errorf("invalid arguments\n%s", usage)
	}
	if len(args) != 1 || (args[0] != "actions" && args[0] != "restore" && !IsAction(args[0])) {
		return "", "", false, fmt.Errorf("invalid arguments\n%s", usage)
	}
	return args[0], "", false, nil
}

func performAction(action string) error {
	if action == "restore" {
		return fmt.Errorf("restore requires a configured shortcut during a running listener session; one-shot commands have no placement history")
	}
	if !IsAction(action) {
		return fmt.Errorf("invalid action: %s", action)
	}
	window, err := openFocused()
	if err != nil {
		return err
	}
	defer window.close()
	ds, primary, err := displays()
	if err != nil {
		return err
	}
	target, err := Placement(window.frame, ds, primary, action)
	if err != nil {
		return err
	}
	return window.apply(target)
}

func execute(args []string, out, errOut io.Writer, action func(string) error, listen func(context.Context, listenerConfig, func(error)) error) error {
	command, configPath, help, err := parseCommand(args)
	if err != nil {
		return err
	}
	if help {
		fmt.Fprint(out, usage)
		return nil
	}
	if command == "actions" {
		fmt.Fprint(out, FormatActionList())
		return nil
	}
	if command != "listen" {
		return action(command)
	}
	config, err := loadListenerConfig(configPath)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	fmt.Fprintf(out, "Starting shortcut listener with %d configured shortcuts. Press Ctrl-C to stop.\n", len(config.Shortcuts))
	return listen(ctx, config, func(err error) { fmt.Fprintln(errOut, "rectanglego:", err) })
}

func main() {
	listen := func(ctx context.Context, config listenerConfig, report func(error)) error {
		session := &actionSession{open: func() (historyWindow, error) { return openFocused() }, displays: displays, repeatedMaximizeRestoresPrevious: config.RepeatedMaximizeRestoresPrevious, subsequentExecutionMode: config.SubsequentExecutionMode, specifiedWidth: config.SpecifiedWidth, specifiedHeight: config.SpecifiedHeight, almostMaximizeWidth: config.AlmostMaximizeWidth, almostMaximizeHeight: config.AlmostMaximizeHeight, sizeOffset: config.SizeOffset, widthStepSize: config.WidthStepSize, minimumWindowWidth: config.MinimumWindowWidth, minimumWindowHeight: config.MinimumWindowHeight, minimumWindowConfigured: true, disableResizeCurtain: !config.CurtainChangeSize, smallerShrinksMaximizedHeight: config.SmallerShrinksMaximizedHeight, uncenteredDirectionalMove: !config.CenteredDirectionalMove, resizeOnDirectionalMove: config.ResizeOnDirectionalMove, centerHalfCycles: config.CenterHalfCycles}
		defer session.Close()
		return runListener(ctx, newHotkeySource(config.Shortcuts), session.Perform, report)
	}
	if err := execute(os.Args[1:], os.Stdout, os.Stderr, performAction, listen); err != nil {
		fmt.Fprintln(os.Stderr, "rectanglego:", err)
		os.Exit(2)
	}
}
