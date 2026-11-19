//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDiagnosticStoreLimits(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "diagnostics")
	for i := 0; i <= diagnosticRecordLimit; i++ {
		if err := appendDiagnostic(dir, fmt.Appendf(nil, "{\"index\":%d}\n", i)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := readDiagnosticStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if lines := bytes.Count(data, []byte{'\n'}); lines != diagnosticRecordLimit || !bytes.HasPrefix(data, []byte("{\"index\":1}\n")) {
		t.Fatalf("retained %d records beginning with %.20s", lines, data)
	}
	large := []byte(fmt.Sprintf("{\"message\":\"%s\"}\n", strings.Repeat("x", diagnosticByteLimit/2)))
	for i := 0; i < 2; i++ {
		if err := appendDiagnostic(dir, large); err != nil {
			t.Fatal(err)
		}
	}
	data, err = readDiagnosticStore(dir)
	if err != nil || !bytes.Equal(data, large) {
		t.Fatalf("expected only newest large record, got %d bytes, error %v", len(data), err)
	}
	for _, entry := range []struct {
		path string
		mode os.FileMode
	}{{dir, 0o700}, {filepath.Join(dir, diagnosticStoreName), 0o600}, {filepath.Join(dir, "write.lock"), 0o600}} {
		info, err := os.Stat(entry.path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != entry.mode {
			t.Fatalf("%s has mode %o, want %o", filepath.Base(entry.path), info.Mode().Perm(), entry.mode)
		}
	}
}

func TestConcurrentDiagnosticWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "diagnostics")
	const count = 30
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Go(func() {
			if err := appendDiagnostic(dir, fmt.Appendf(nil, "%d\n", i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	data, err := readDiagnosticStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		seen[line] = true
	}
	if len(seen) != count {
		t.Fatalf("got %d unique records, want %d", len(seen), count)
	}
}

func TestDiagnosticExportIsReadOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir, err := diagnosticStoreDir()
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := execute([]string{"diagnostics", "export"}, &output, &output, nil, nil); err != nil || output.Len() != 0 {
		t.Fatalf("empty export: %q, error %v", output.String(), err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("empty export must not create the store, got stat error %v", err)
	}
	capture := diagnosticCapture{out: &output}
	diagnosticReporter(capture, true)(fmt.Errorf("confidential config path"))
	data := output.String()
	output.Reset()
	if err := execute([]string{"diagnostics", "export"}, &output, &output, nil, nil); err != nil || output.String() != data {
		t.Fatalf("export = %q, expected %q, error %v", output.String(), data, err)
	}
	scanner := bufio.NewScanner(&output)
	if !scanner.Scan() || strings.Contains(scanner.Text(), "confidential") || scanner.Scan() {
		t.Fatalf("expected one redacted diagnostic")
	}
}

func TestDiagnosticStoreRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "unrelated")
	if err := os.WriteFile(target, []byte("private data"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, diagnosticStoreName)
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := readDiagnosticStore(dir); err == nil {
		t.Fatal("export followed a symlink")
	}
	if err := appendDiagnostic(dir, []byte("{}\n")); err == nil {
		t.Fatal("capture accepted a symlink destination")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "private data" {
		t.Fatalf("unrelated file changed, error %v", err)
	}
}
