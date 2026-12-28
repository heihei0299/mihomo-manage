package manager

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/service"
)

func (m *lifecycleManager) Uninstall(ctx context.Context, keepBackup bool, onProgress ProgressCallback) error {
	release, lockErr := m.lock.Acquire(ctx)
	if lockErr != nil {
		return lockErr
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.recoverUpgradeTransaction(ctx); err != nil {
		return fmt.Errorf("recovering interrupted upgrade: %w", err)
	}
	installed, err := m.fs.FileExists(binaryPath)
	if err != nil {
		return fmt.Errorf("checking mihomo installation: %w", err)
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	if err := m.schedule.StopSchedule(ctx); err != nil {
		return fmt.Errorf("stop subscription schedule: %w", err)
	}

	onProgress(ProgressEvent{Phase: PhaseUninstallStop, Message: "Stopping mihomo"})
	running, err := m.svcMgr.IsRunning(ctx, ServiceName)
	if err != nil {
		return fmt.Errorf("check service state: %w", err)
	}
	if running {
		if err := m.svcMgr.Stop(ctx, ServiceName); err != nil {
			return fmt.Errorf("stop failed: %w", err)
		}
	}
	onProgress(ProgressEvent{Phase: PhaseUninstallStop, Message: "Stopped"})

	onProgress(ProgressEvent{Phase: PhaseUninstallDeregister, Message: "Removing service"})
	if err := m.svcMgr.Unregister(ctx, ServiceName); err != nil {
		return fmt.Errorf("unregister failed: %w", err)
	}
	if err := m.removeServiceUnit(ctx); err != nil {
		return fmt.Errorf("remove service unit: %w", err)
	}
	onProgress(ProgressEvent{Phase: PhaseUninstallDeregister, Message: "Service removed"})

	onProgress(ProgressEvent{Phase: PhaseUninstallCleanup, Message: "Cleaning up files"})
	if keepBackup {
		backupPath := fmt.Sprintf("%s.bak.%d", installRoot, time.Now().Unix())
		if err := m.fs.Rename(installRoot, backupPath); err != nil {
			return fmt.Errorf("backup uninstall files: %w", err)
		}
		onProgress(ProgressEvent{Phase: PhaseUninstallCleanup, Message: "Files backed up to " + backupPath})
		return nil
	}

	var cleanupErrs []error
	for _, path := range []string{installRoot, managerRoot} {
		if err := m.fs.RemoveAll(path); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("remove %s: %w", path, err))
		}
	}
	if err := errors.Join(cleanupErrs...); err != nil {
		return err
	}
	onProgress(ProgressEvent{Phase: PhaseUninstallCleanup, Message: "Files removed"})
	return nil
}

func (m *lifecycleManager) removeServiceUnit(ctx context.Context) error {
	servicePath, err := service.UnitPathFor(runtime.GOOS)
	if err != nil {
		return nil
	}
	exists, err := m.fs.FileExists(servicePath)
	if err != nil {
		return fmt.Errorf("checking service unit: %w", err)
	}
	if !exists {
		return nil
	}
	if err := m.fs.RemoveAll(servicePath); err != nil {
		return err
	}
	if runtime.GOOS == "linux" && m.cmd != nil {
		if _, err := m.cmd.RunCommand(ctx, "systemctl", "daemon-reload"); err != nil {
			return fmt.Errorf("systemctl daemon-reload: %w", err)
		}
	}
	return nil
}
