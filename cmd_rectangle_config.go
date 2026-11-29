package main

import "strings"

// parseImportRectangleConfigCommand returns the file to import.
func parseImportRectangleConfigCommand(args []string) (string, error) {
	if len(args) == 2 && args[1] != "" && !strings.HasPrefix(args[1], "-") {
		return args[1], nil
	}
	return "", invalidArguments()
}

func runImportRectangleConfigCommand(call commandCall) error {
	return runRectangleImport(call.configPath, call.out, call.errOut)
}

func parseExportRectangleConfigCommand(args []string) (string, error) {
	if len(args) == 1 {
		return "", nil
	}
	if len(args) == 3 && args[1] == "--config" && args[2] != "" {
		return args[2], nil
	}
	return "", invalidArguments()
}

func runExportRectangleConfigCommand(call commandCall) error {
	return runRectangleExport(call.configPath, call.out, call.errOut)
}
