package main

func parseOpenURLCommand(args []string) (string, error) {
	_, configPath, err := parseOpenURLArgs(args)
	return configPath, err
}

func runOpenURLCommand(call commandCall) error {
	return runOpenURL(call.args, call.out, call.action, openURLDeps{frontmost: commandFrontmostBundleID, write: WriteSettingsFile, placement: call.outcome})
}
