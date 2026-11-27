//go:build darwin || linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
			if (err == nil) != tc.ok {
				t.Fatalf("append error = %v; want success %v", err, tc.ok)
			}
			if _, statErr := os.Stat(dir); !tc.ok && !os.IsNotExist(statErr) {
				t.Errorf("a rejected record created the store: %v", statErr)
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
			if err := appendDiagnostic(dir, []byte("one\n")); err != nil {
				t.Fatal(err)
			}
			if err := tc.spoil(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := readDiagnosticStore(dir); err == nil {
				t.Error("read accepted the store")
			}
			if err := appendDiagnostic(dir, []byte("two\n")); err == nil {
				t.Error("append accepted the store")
			}
		})
	}
}

func TestDiagnosticStoreDirectoryIsAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDiagnosticStore(path); err == nil {
		t.Error("read accepted a file as the store directory")
	}
	if err := appendDiagnostic(path, []byte("one\n")); err == nil {
		t.Error("append accepted a file as the store directory")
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
			t.Errorf("capture wrote %q, %v", out.String(), err)
		}
		if err := exportDiagnostics(&out, exportFilter{}); err == nil {
			t.Error("export without a cache directory succeeded")
		}
	})
	t.Run("temp home", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
		var out bytes.Buffer
		if err := exportDiagnostics(&out, exportFilter{}); err != nil || out.Len() != 0 {
			t.Fatalf("export of an absent store = %q, %v", out.String(), err)
		}
		if _, err := (diagnosticCapture{&bytes.Buffer{}}).Write([]byte(`{"status":"failed"}` + "\n")); err != nil {
			t.Fatal(err)
		}
		if err := exportDiagnostics(&out, exportFilter{outcome: "failed"}); err != nil || !strings.Contains(out.String(), "failed") {
			t.Fatalf("export = %q, %v", out.String(), err)
		}
		dir, err := diagnosticStoreDir()
		if err != nil || !strings.HasPrefix(dir, home) {
			t.Fatalf("store directory %q, %v is outside the temp home", dir, err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := exportDiagnostics(&out, exportFilter{}); err == nil {
			t.Error("export read a shared store")
		}
	})
}
