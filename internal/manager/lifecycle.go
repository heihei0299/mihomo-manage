package manager

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/heihei0299/mihomo-manage/internal/service"
)

type lifecycleManager struct {
	fs       FileSystem
	cmd      CommandRunner
	source   ReleaseSource
	svcMgr   LifecycleService
	schedule ScheduleManager
	lock     OperationLock
}

func NewLifecycleManager(fs FileSystem, cmd CommandRunner, source ReleaseSource, svcMgr LifecycleService, schedule ScheduleManager, lock OperationLock) LifecycleManager {
	if schedule == nil {
		panic("manager: schedule manager is required")
	}
	if lock == nil {
		panic("manager: lifecycle operation lock is required")
	}
	return &lifecycleManager{fs: fs, cmd: cmd, source: source, svcMgr: svcMgr, schedule: schedule, lock: lock}
}

func (m *lifecycleManager) resolveVersion(ctx context.Context, version string) (string, error) {
	if version != "latest" {
		return version, nil
	}
	tag, err := m.source.LatestVersion(ctx, "MetaCubeX", "mihomo")
	if err != nil {
		return "", fmt.Errorf("resolve latest version: %w", err)
	}
	if strings.TrimSpace(tag) == "" {
		return "", errors.New("resolve latest version: release has no tag")
	}
	return tag, nil
}

func (m *lifecycleManager) ensureInstallTargetAvailable() error {
	paths := []string{binaryPath, configDir}
	if servicePath, err := service.UnitPathFor(runtime.GOOS); err == nil {
		paths = append(paths, servicePath)
	}
	for _, target := range paths {
		exists, err := m.fs.FileExists(target)
		if err != nil {
			return fmt.Errorf("checking existing installation %s: %w", target, err)
		}
		if exists {
			return ErrMihomoAlreadyInstalled
		}
	}
	return nil
}

func cleanupArtifacts(fs FileSystem, paths ...string) error {
	var cleanupErrs []error
	for _, path := range paths {
		if err := fs.RemoveAll(path); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("remove %s: %w", path, err))
		}
	}
	return errors.Join(cleanupErrs...)
}

func withCleanupError(primary error, fs FileSystem, paths ...string) error {
	if cleanupErr := cleanupArtifacts(fs, paths...); cleanupErr != nil {
		return errors.Join(primary, fmt.Errorf("cleanup failed: %w", cleanupErr))
	}
	return primary
}

func (m *lifecycleManager) ListVersions(ctx context.Context) ([]VersionInfo, error) {
	versions, err := m.source.ListVersions(ctx, "MetaCubeX", "mihomo", 5)
	if err != nil {
		return nil, fmt.Errorf("list versions: %w", err)
	}
	if len(versions) == 0 {
		return nil, errors.New("no versions available")
	}
	return versions, nil
}
