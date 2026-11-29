package main

func parseLoginItemCommand(args []string) (string, error) {
	parsed, err := parseLoginItemArgs(args)
	return parsed.configPath, err
}

func runLoginItemCLI(call commandCall) error {
	parsed, err := parseLoginItemArgs(call.args)
	if err != nil {
		return err
	}
	agent, backend, err := defaultLaunchAtLogin()
	if err != nil {
		return err
	}
	return runLoginItemCommand(parsed, agent, backend, call.out)
}
