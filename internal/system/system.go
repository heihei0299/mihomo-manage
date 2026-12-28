// Package system is the production OS boundary adapter for files, commands,
// and release downloads, including managed-owner and permission handoff.
package system

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/heihei0299/mihomo-manage/internal/platform"
	"github.com/heihei0299/mihomo-manage/internal/release"
)

// OS is the production adapter for filesystem, command, and release-source
// operations. Keep these methods as stdlib/network boundary adapters only.
type OS struct {
	// ApplyOwner hands a created path to the managed user. The composition
	// root wires ownership.Apply; nil leaves ownership with the current process.
	ApplyOwner func(path string) error
}

func (s OS) applyOwner(path string) error {
	if s.ApplyOwner == nil {
		return nil
	}
	return s.ApplyOwner(path)
}

func (OS) FileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func (OS) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (s OS) WriteFile(path string, data []byte, perm uint32) error {
	// Apply permissions before truncating an existing file: WriteFile's mode
	// argument alone only protects newly created files.
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, os.FileMode(perm))
	if err != nil {
		return err
	}
	defer out.Close()
	if err := s.applyOwner(path); err != nil {
		return err
	}
	if err := out.Chmod(os.FileMode(perm)); err != nil {
		return err
	}
	if err := platform.ProtectPathPermissions(path, perm); err != nil {
		return err
	}
	if err := out.Truncate(0); err != nil {
		return err
	}
	if _, err := out.Write(data); err != nil {
		return err
	}
	return out.Close()
}

func (OS) RemoveAll(path string) error {
	return os.RemoveAll(path)
}

func (OS) Rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func (s OS) MkdirAll(path string, perm uint32) error {
	created, err := missingDirs(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(path, os.FileMode(perm)); err != nil {
		return err
	}
	for _, dir := range created {
		if err := s.applyOwner(dir); err != nil {
			return err
		}
	}
	return platform.ProtectPathPermissions(path, perm)
}

// missingDirs lists path and its ancestors that do not exist yet, top-down, so
// MkdirAll hands every directory it creates to the managed owner.
func missingDirs(path string) ([]string, error) {
	var missing []string
	for current := filepath.Clean(path); ; {
		if _, err := os.Lstat(current); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		missing = append(missing, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	for i, j := 0, len(missing)-1; i < j; i, j = i+1, j-1 {
		missing[i], missing[j] = missing[j], missing[i]
	}
	return missing, nil
}

func (OS) Chmod(path string, perm uint32) error {
	if err := os.Chmod(path, os.FileMode(perm)); err != nil {
		return err
	}
	return platform.ProtectPathPermissions(path, perm)
}

func (OS) ReadDir(path string) ([]fs.DirEntry, error) {
	return os.ReadDir(path)
}

func (OS) RunCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return strings.TrimSpace(string(out)), nil
}

func (OS) RunCommandIgnoreExit(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		if _, ok := err.(*exec.ExitError); ok {
			return string(out), nil
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// releaseSource returns the production release adapter. Each call builds its own
// client so proxy configuration is read at call time and no mutable package
// global is shared across processes or tests.
func (s OS) releaseSource() *release.Remote {
	return release.NewSource(s.prepareReleaseFile)
}

// prepareReleaseFile applies managed ownership and platform permissions to a
// freshly created download.
func (s OS) prepareReleaseFile(path string) error {
	if err := s.applyOwner(path); err != nil {
		return err
	}
	return platform.ProtectPathPermissions(path, platform.FilePermPrivateRW)
}

func (s OS) Download(ctx context.Context, rawURL, dest string) error {
	return s.releaseSource().Download(ctx, rawURL, dest)
}

func (s OS) ExpectedChecksum(ctx context.Context, owner, repo, version, assetName string) (string, error) {
	return s.releaseSource().ExpectedChecksum(ctx, owner, repo, version, assetName)
}

func (s OS) ListVersions(ctx context.Context, owner, repo string, limit int) ([]release.Version, error) {
	return s.releaseSource().ListVersions(ctx, owner, repo, limit)
}

func (s OS) LatestVersion(ctx context.Context, owner, repo string) (string, error) {
	return s.releaseSource().LatestVersion(ctx, owner, repo)
}
