//go:build darwin || linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const diagnosticStoreName = "records.jsonl"

func checkDiagnosticDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("diagnostic directory must be private")
	}
	return nil
}

func openDiagnosticFile(path string, flags int) (*os.File, error) {
	fd, err := syscall.Open(path, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "open diagnostic file", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err == nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0) {
		err = errors.New("diagnostic file must be private and regular")
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func readDiagnosticStore(dir string) ([]byte, error) {
	if err := checkDiagnosticDir(dir); err != nil {
		return nil, err
	}
	file, err := openDiagnosticFile(filepath.Join(dir, diagnosticStoreName), syscall.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, diagnosticByteLimit+1))
	if len(data) > diagnosticByteLimit {
		return nil, errors.New("diagnostic store exceeds the size limit")
	}
	return data, err
}

func appendDiagnostic(dir string, record []byte) error {
	if len(record) == 0 || len(record) > diagnosticByteLimit || record[len(record)-1] != '\n' {
		return errors.New("invalid diagnostic record size or delimiter")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkDiagnosticDir(dir); err != nil {
		return err
	}
	lock, err := openDiagnosticFile(filepath.Join(dir, "write.lock"), syscall.O_RDWR|syscall.O_CREAT)
	if err != nil {
		return err
	}
	defer lock.Close()
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("lock diagnostic store: %w", err)
	}
	data, err := readDiagnosticStore(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data = append(data, record...)
	count := bytes.Count(data, []byte{'\n'})
	for len(data) > diagnosticByteLimit || count > diagnosticRecordCap() {
		data = data[bytes.IndexByte(data, '\n')+1:]
		count--
	}

	// Readers see the old or new complete snapshot, so exporting needs no lock.
	// A fixed staging path, protected by the writer lock, bounds leftover
	// storage even if a process exits before replacing the snapshot.
	staging := filepath.Join(dir, ".records.tmp")
	if err := os.Remove(staging); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := openDiagnosticFile(staging, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL)
	if err != nil {
		return err
	}
	defer os.Remove(staging)
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(staging, filepath.Join(dir, diagnosticStoreName))
}
