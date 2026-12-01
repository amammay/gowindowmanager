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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiagnosticStoreLimits(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "diagnostics")
	for i := 0; i <= diagnosticRecordLimit; i++ {
		noErr(t, appendDiagnostic(dir, fmt.Appendf(nil, "{\"index\":%d}\n", i)))
	}
	data, err := readDiagnosticStore(dir)
	require.NoError(t, err)
	{
		lines := bytes.Count(data, []byte{'\n'})
		require.Falsef(t, lines != diagnosticRecordLimit || !bytes.HasPrefix(data, []byte("{\"index\":1}\n")), "retained %d records beginning with %.20s", lines, data)
	}
	large := []byte(fmt.Sprintf("{\"message\":\"%s\"}\n", strings.Repeat("x", diagnosticByteLimit/2)))
	for i := 0; i < 2; i++ {
		noErr(t, appendDiagnostic(dir, large))
	}
	data, err = readDiagnosticStore(dir)
	require.Falsef(t, err != nil || !bytes.Equal(data, large), "expected only newest large record, got %d bytes, error %v", len(data), err)
	for _, entry := range []struct {
		path string
		mode os.FileMode
	}{{dir, 0o700}, {filepath.Join(dir, diagnosticStoreName), 0o600}, {filepath.Join(dir, "write.lock"), 0o600}} {
		t.Run(entry.path, func(t *testing.T) {
			info, err := os.Stat(entry.path)
			require.NoError(t, err)
			if info.Mode().Perm() != entry.mode {
				require.FailNowf(t, "test failure", "%s has mode %o, want %o", filepath.Base(entry.path), info.Mode().Perm(), entry.mode)
			}
		})
	}
}

func TestConcurrentDiagnosticWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "diagnostics")
	const count = 30
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Go(func() {
			{
				err := appendDiagnostic(dir, fmt.Appendf(nil, "%d\n", i))
				assert.NoError(t, err)
			}
		})
	}
	wg.Wait()
	data, err := readDiagnosticStore(dir)
	require.NoError(t, err)
	seen := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		seen[line] = true
	}
	require.Lenf(t, seen, count, "got %d unique records, want %d", len(seen), count)
}

func TestDiagnosticExportIsReadOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir, err := diagnosticStoreDir()
	require.NoError(t, err)
	var output bytes.Buffer
	if err := execute([]string{"diagnostics", "export"}, &output, &output, nil, nil); err != nil || output.Len() != 0 {
		require.FailNowf(t, "test failure", "empty export: %q, error %v", output.String(), err)
	}
	{
		_, err := os.Stat(dir)
		require.Truef(t, os.IsNotExist(err), "empty export must not create the store, got stat error %v", err)
	}
	capture := diagnosticCapture{out: &output}
	diagnosticReporter(capture, true)(fmt.Errorf("confidential config path"))
	data := output.String()
	output.Reset()
	if err := execute([]string{"diagnostics", "export"}, &output, &output, nil, nil); err != nil || output.String() != data {
		require.FailNowf(t, "test failure", "export = %q, expected %q, error %v", output.String(), data, err)
	}
	scanner := bufio.NewScanner(&output)
	require.Falsef(t, !scanner.Scan() || strings.Contains(scanner.Text(), "confidential") || scanner.Scan(), "expected one redacted diagnostic")
}

func TestDiagnosticStoreRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "unrelated")
	noErr(t, os.WriteFile(target, []byte("private data"), 0o600))
	path := filepath.Join(dir, diagnosticStoreName)
	noErr(t, os.Symlink(target, path))
	{
		_, err := readDiagnosticStore(dir)
		require.Error(t, err, "export followed a symlink")
	}
	{
		err := appendDiagnostic(dir, []byte("{}\n"))
		require.Error(t, err, "capture accepted a symlink destination")
	}
	{
		data, err := os.ReadFile(target)
		require.Falsef(t, err != nil || string(data) != "private data", "unrelated file changed, error %v", err)
	}
}
