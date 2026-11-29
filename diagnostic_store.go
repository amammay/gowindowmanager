package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const (
	diagnosticsCommand    = "diagnostics"
	diagnosticRecordLimit = 256
	diagnosticByteLimit   = 256 * 1024
)

func diagnosticStoreDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "gowindowmanager", "diagnostics"), nil
}

// diagnosticCapture receives only encoded structured records. Capture is best
// effort so a full or inaccessible cache cannot affect command behavior.
type diagnosticCapture struct{ out io.Writer }

func (capture diagnosticCapture) Write(p []byte) (int, error) {
	if dir, err := diagnosticStoreDir(); err == nil {
		_ = appendDiagnostic(dir, p)
	}
	return capture.out.Write(p)
}

func exportDiagnostics(out io.Writer, filter exportFilter) error {
	dir, err := diagnosticStoreDir()
	if err != nil {
		return err
	}
	data, err := readDiagnosticStore(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = out.Write(filterDiagnostics(data, filter))
	return err
}
