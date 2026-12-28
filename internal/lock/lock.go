// Package lock provides the cross-platform file locks that serialize manager
// side effects; callers supply paths and map busy errors to their own domain.
package lock

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrBusy is returned when the wait expires without a caller-specific busy
// error being configured.
var ErrBusy = errors.New("lock busy")

// File serializes side effects through an OS file lock with a bounded wait.
type File struct {
	path       string
	fallback   string
	wait       time.Duration
	busy       error
	applyOwner func(path string) error
}

// NewFile builds a file lock. fallback is used when the primary path is not
// writable; busy is the branchable error returned when wait expires.
func NewFile(path, fallback string, wait time.Duration, busy error, applyOwner func(string) error) *File {
	if busy == nil {
		busy = ErrBusy
	}
	return &File{path: path, fallback: fallback, wait: wait, busy: busy, applyOwner: applyOwner}
}

// Acquire takes the lock or waits until wait expires or ctx is done.
func (l *File) Acquire(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := openOperationLock(l.path, l.fallback, l.applyOwner)
	if err != nil {
		return nil, fmt.Errorf("opening operation lock: %w", err)
	}

	release := func() {
		_ = unlockOperationFile(file)
		_ = file.Close()
	}
	tryLock := func() error {
		return lockOperationFile(file)
	}
	if err := tryLock(); err == nil {
		return release, nil
	} else if !operationLockBusy(err) {
		_ = file.Close()
		return nil, fmt.Errorf("acquiring update lock: %w", err)
	}

	deadline := time.NewTimer(l.wait)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-deadline.C:
			_ = file.Close()
			return nil, l.busy
		case <-ticker.C:
			if err := tryLock(); err == nil {
				return release, nil
			} else if !operationLockBusy(err) {
				_ = file.Close()
				return nil, fmt.Errorf("acquiring update lock: %w", err)
			}
		}
	}
}

// EnsureFile creates the lock file with the permissions unprivileged runs need
// to open it, and hands its directory and file to the managed owner.
func EnsureFile(path string, applyOwner func(string) error) error {
	file, err := createOperationLock(path, applyOwner)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := applyPathOwner(applyOwner, dir); err != nil {
		return err
	}
	if err := applyPathOwner(applyOwner, path); err != nil {
		return err
	}
	// Legacy releases created the lock directory 0700, which keeps every
	// unprivileged run out even after the file itself became readable.
	return os.Chmod(dir, 0o755)
}

// openOperationLock opens the shared lock file. Flock only needs a descriptor,
// not write access, so the file stays readable for every user even when an
// elevated run owns it.
func openOperationLock(path, fallback string, applyOwner func(string) error) (*os.File, error) {
	file, err := createOperationLock(path, applyOwner)
	if err == nil {
		return file, nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	// A fresh boot leaves /run root-only. Serializing through the manager state
	// tree still keeps unprivileged writers apart until an elevated run
	// recreates the platform lock.
	return createOperationLock(fallback, applyOwner)
}

func createOperationLock(path string, applyOwner func(string) error) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0o644); err != nil && !errors.Is(err, fs.ErrPermission) {
		_ = file.Close()
		return nil, err
	}
	if err := applyPathOwner(applyOwner, path); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func applyPathOwner(applyOwner func(string) error, path string) error {
	if applyOwner == nil {
		return nil
	}
	return applyOwner(path)
}
