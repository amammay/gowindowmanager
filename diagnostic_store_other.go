//go:build !darwin && !linux

package main

import "errors"

var errDiagnosticStoreUnsupported = errors.New("diagnostic capture and export are only available on macOS and Linux")

func readDiagnosticStore(string) ([]byte, error) { return nil, errDiagnosticStoreUnsupported }
func appendDiagnostic(string, []byte) error      { return errDiagnosticStoreUnsupported }
