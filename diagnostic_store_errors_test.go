//go:build darwin || linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiagnosticStoreRejectsBadRecords(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record []byte
		ok     bool
	}{
		{"empty", nil, false},
		{"unterminated", []byte(`{"a":1}`), false},
		{"one byte over the limit", append(bytes.Repeat([]byte("a"), diagnosticByteLimit), '\n'), false},
		{"exactly the limit", append(bytes.Repeat([]byte("a"), diagnosticByteLimit-1), '\n'), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			err := appendDiagnostic(dir, tc.record)
			require.Equalf(t, tc.ok, err == nil, "append error = %v; want success %v", err, tc.ok)
			{
				_, statErr := os.Stat(dir)
				assert.Falsef(t, !tc.ok && !os.IsNotExist(statErr), "a rejected record created the store: %v", statErr)
			}
		})
	}
}

// The store is read and written only while the directory and its files are
// private regular files.
func TestDiagnosticStoreRejectsUnsafeFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(dir string) error
	}{
		{"shared directory", func(dir string) error { return os.Chmod(dir, 0o750) }},
		{"readable records", func(dir string) error { return os.Chmod(filepath.Join(dir, diagnosticStoreName), 0o640) }},
		{"records are a directory", func(dir string) error {
			path := filepath.Join(dir, diagnosticStoreName)
			if err := os.Remove(path); err != nil {
				return err
			}
			return os.Mkdir(path, 0o700)
		}},
		{"oversized records", func(dir string) error {
			return os.Truncate(filepath.Join(dir, diagnosticStoreName), diagnosticByteLimit+1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			noErr(t, appendDiagnostic(dir, []byte("one\n")))
			noErr(t, tc.spoil(dir))
			{
				_, err := readDiagnosticStore(dir)
				require.Error(t, err, "read accepted the store")
			}
			{
				err := appendDiagnostic(dir, []byte("two\n"))
				assert.Error(t, err, "append accepted the store")
			}
		})
	}
}

func TestDiagnosticStoreDirectoryIsAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store")
	noErr(t, os.WriteFile(path, nil, 0o600))
	{
		_, err := readDiagnosticStore(path)
		require.Error(t, err, "read accepted a file as the store directory")
	}
	{
		err := appendDiagnostic(path, []byte("one\n"))
		assert.Error(t, err, "append accepted a file as the store directory")
	}
}

// Capture is best effort: output still reaches the caller when the cache cannot
// be used, and export reports the store's problem instead of printing nothing.
func TestDiagnosticCaptureAndExport(t *testing.T) {
	t.Run("no home", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_CACHE_HOME", "")
		var out bytes.Buffer
		if _, err := (diagnosticCapture{&out}).Write([]byte("record\n")); err != nil || out.String() != "record\n" {
			assert.Failf(t, "test failure", "capture wrote %q, %v", out.String(), err)
		}
		{
			err := exportDiagnostics(&out, exportFilter{})
			assert.Error(t, err, "export without a cache directory succeeded")
		}
	})
	t.Run("temp home", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
		var out bytes.Buffer
		if err := exportDiagnostics(&out, exportFilter{}); err != nil || out.Len() != 0 {
			require.FailNowf(t, "test failure", "export of an absent store = %q, %v", out.String(), err)
		}
		{
			_, err := (diagnosticCapture{&bytes.Buffer{}}).Write([]byte(`{"status":"failed"}` + "\n"))
			require.NoError(t, err)
		}
		if err := exportDiagnostics(&out, exportFilter{outcome: "failed"}); err != nil || !strings.Contains(out.String(), "failed") {
			require.FailNowf(t, "test failure", "export = %q, %v", out.String(), err)
		}
		dir, err := diagnosticStoreDir()
		require.Falsef(t, err != nil || !strings.HasPrefix(dir, home), "store directory %q, %v is outside the temp home", dir, err)
		noErr(t, os.Chmod(dir, 0o755))
		{
			err := exportDiagnostics(&out, exportFilter{})
			assert.Error(t, err, "export read a shared store")
		}
	})
}
