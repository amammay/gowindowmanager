package main

func parseDiagnosticsCommand(args []string) (string, error) {
	if len(args) >= 2 && args[1] == "export" {
		_, err := parseExportFilter(args[2:], outcomeClock())
		return "", err
	}
	return "", invalidArguments()
}

func runDiagnosticsCommand(call commandCall) error {
	filter, err := parseExportFilter(call.args[2:], outcomeClock())
	if err != nil {
		return &classifiedDiagnosticError{diagnosticInvalidArguments, err}
	}
	return exportDiagnostics(call.out, filter)
}
