package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// Upgrade is transactional around binary replacement.
//
// Recovery contract:
//
//	failure before backup       -> leave installed binary untouched
//	failure after service stop  -> resume the previously running service
//	failure after backup        -> restore the old binary
//	failure after replacement   -> restore old binary and prior running state
//	rollback failure            -> return both primary and rollback errors
//	interrupted process         -> next lifecycle writer restores journaled state
func (m *lifecycleManager) Upgrade(ctx context.Context, version string, onProgress ProgressCallback) (upgradeErr error) {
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

	onProgress(ProgressEvent{Phase: PhaseUpgradeCheck, Message: "Checking upgrade target"})
	resolvedVersion, err := m.resolveVersion(ctx, version)
	if err != nil {
		onProgress(ProgressEvent{Phase: PhaseUpgradeCheck, Message: "Version lookup failed", Error: err})
		return err
	}

	tempPath, err := m.downloadAndDecompress(ctx, resolvedVersion, onProgress, PhaseUpgradeCheck, PhaseUpgradeFetch)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return withCleanupError(err, m.fs, tempPath)
	}

	reportFailure := func(phase InstallationPhase, message string, failure error) error {
		onProgress(ProgressEvent{Phase: phase, Message: message, Error: failure})
		return failure
	}
	onProgress(ProgressEvent{Phase: PhaseUpgradeStop, Message: "Stopping mihomo"})
	wasRunning, statusErr := m.svcMgr.IsRunning(ctx, ServiceName)
	if statusErr != nil {
		failure := withCleanupError(fmt.Errorf("check service state: %w", statusErr), m.fs, tempPath)
		return reportFailure(PhaseUpgradeStop, "Service state check failed", failure)
	}
	original, err := m.fs.ReadFile(binaryPath)
	if err != nil {
		return withCleanupError(fmt.Errorf("reading original binary: %w", err), m.fs, tempPath)
	}
	transaction := upgradeTransaction{State: "in-progress", OldHash: lifecycleBinaryHash(original), WasRunning: wasRunning, TempPath: tempPath}
	if err := m.writeUpgradeTransaction(transaction); err != nil {
		return withCleanupError(fmt.Errorf("recording upgrade transaction: %w", err), m.fs, tempPath)
	}
	defer func() {
		if upgradeErr != nil {
			upgradeErr = errors.Join(upgradeErr, m.recoverUpgradeTransaction(ctx))
		}
	}()
	resumeService := func() error {
		if !wasRunning {
			return nil
		}
		resumeCtx := context.WithoutCancel(ctx)
		if err := m.svcMgr.Start(resumeCtx, ServiceName); err != nil {
			return fmt.Errorf("resume service: %w", err)
		}
		running, err := m.svcMgr.IsRunning(resumeCtx, ServiceName)
		if err != nil {
			return fmt.Errorf("confirm resumed service: %w", err)
		}
		if !running {
			return errors.New("resumed service is not running")
		}
		return nil
	}
	if wasRunning {
		if err := m.svcMgr.Stop(ctx, ServiceName); err != nil {
			failure := withCleanupError(withRecoveryError(fmt.Errorf("stop failed: %w", err), resumeService()), m.fs, tempPath)
			return reportFailure(PhaseUpgradeStop, "Stop failed; service recovery attempted", failure)
		}
	}
	onProgress(ProgressEvent{Phase: PhaseUpgradeStop, Message: "Stopped"})
	if err := ctx.Err(); err != nil {
		failure := withCleanupError(errors.Join(err, resumeService()), m.fs, tempPath)
		return reportFailure(PhaseUpgradeStop, "Upgrade canceled", failure)
	}

	onProgress(ProgressEvent{Phase: PhaseUpgradeReplace, Message: "Backing up old binary"})
	if err := m.fs.MkdirAll(backupDir, filePermUserRWX); err != nil {
		failure := withCleanupError(errors.Join(fmt.Errorf("create backup directory: %w", err), resumeService()), m.fs, tempPath)
		return reportFailure(PhaseUpgradeReplace, "Backup failed", failure)
	}
	backupPath := backupDir + "/mihomo.bak"
	if err := m.fs.Rename(binaryPath, backupPath); err != nil {
		failure := withCleanupError(errors.Join(fmt.Errorf("backup binary: %w", err), resumeService()), m.fs, tempPath)
		return reportFailure(PhaseUpgradeReplace, "Backup failed", failure)
	}
	if err := ctx.Err(); err != nil {
		failure := withRollbackError(err, m.restoreBinary(ctx, backupPath, tempPath, wasRunning, wasRunning))
		return reportFailure(PhaseUpgradeReplace, "Upgrade canceled; rolled back", failure)
	}

	onProgress(ProgressEvent{Phase: PhaseUpgradeReplace, Message: "Replacing binary"})
	if err := m.fs.Chmod(tempPath, filePermUserRWX); err != nil {
		failure := withRollbackError(fmt.Errorf("chmod failed: %w", err), m.restoreBinary(ctx, backupPath, tempPath, wasRunning, wasRunning))
		return reportFailure(PhaseUpgradeReplace, "Replacement failed; rolled back", failure)
	}
	if err := m.fs.Rename(tempPath, binaryPath); err != nil {
		failure := withRollbackError(fmt.Errorf("rename failed: %w", err), m.restoreBinary(ctx, backupPath, tempPath, wasRunning, wasRunning))
		return reportFailure(PhaseUpgradeReplace, "Replacement failed; rolled back", failure)
	}
	onProgress(ProgressEvent{Phase: PhaseUpgradeReplace, Message: "Binary replaced"})
	if err := ctx.Err(); err != nil {
		failure := withRollbackError(err, m.restoreBinary(ctx, backupPath, "", wasRunning, true))
		return reportFailure(PhaseUpgradeReplace, "Upgrade canceled; rolled back", failure)
	}

	if !wasRunning {
		running, err := m.svcMgr.IsRunning(ctx, ServiceName)
		if err != nil {
			failure := withRollbackError(fmt.Errorf("confirm service stopped: %w", err), m.restoreBinary(ctx, backupPath, "", wasRunning, true))
			return reportFailure(PhaseUpgradeStart, "Stopped-state confirmation failed; rolled back", failure)
		}
		if running {
			failure := withRollbackError(errors.New("service did not remain stopped after upgrade"), m.restoreBinary(ctx, backupPath, "", wasRunning, true))
			return reportFailure(PhaseUpgradeStart, "Stopped-state confirmation failed; rolled back", failure)
		}
		if err := m.completeUpgradeTransaction(transaction); err != nil {
			return err
		}
		onProgress(ProgressEvent{Phase: PhaseUpgradeStart, Message: "Keeping mihomo stopped"})
		return nil
	}

	onProgress(ProgressEvent{Phase: PhaseUpgradeStart, Message: "Starting mihomo"})
	if err := m.svcMgr.Start(ctx, ServiceName); err != nil {
		failure := withRollbackError(fmt.Errorf("start failed: %w", err), m.restoreBinary(ctx, backupPath, "", wasRunning, true))
		return reportFailure(PhaseUpgradeStart, "Start failed; rolled back", failure)
	}
	if err := ctx.Err(); err != nil {
		failure := withRollbackError(err, m.restoreBinary(ctx, backupPath, "", wasRunning, true))
		return reportFailure(PhaseUpgradeStart, "Upgrade canceled; rolled back", failure)
	}
	running, err := m.svcMgr.IsRunning(ctx, ServiceName)
	if err != nil {
		failure := withRollbackError(fmt.Errorf("confirm service running: %w", err), m.restoreBinary(ctx, backupPath, "", wasRunning, true))
		return reportFailure(PhaseUpgradeStart, "Running-state confirmation failed; rolled back", failure)
	}
	if !running {
		failure := withRollbackError(errors.New("service did not become running after start"), m.restoreBinary(ctx, backupPath, "", wasRunning, true))
		return reportFailure(PhaseUpgradeStart, "Running-state confirmation failed; rolled back", failure)
	}
	if err := m.completeUpgradeTransaction(transaction); err != nil {
		return err
	}
	onProgress(ProgressEvent{Phase: PhaseUpgradeStart, Message: "Running " + resolvedVersion})

	return nil
}

func withRecoveryError(primary, recovery error) error {
	if recovery == nil {
		return primary
	}
	return errors.Join(primary, fmt.Errorf("recovery failed: %w", recovery))
}

func withRollbackError(primary, rollback error) error {
	if rollback == nil {
		return primary
	}
	return errors.Join(primary, fmt.Errorf("rollback failed; manual recovery may be required: %w", rollback))
}

func (m *lifecycleManager) restoreBinary(ctx context.Context, backupPath, tempPath string, restart, stopBeforeRestore bool) error {
	rollbackCtx := context.WithoutCancel(ctx)
	var restoreErrs []error
	serviceStopped := true
	if restart || stopBeforeRestore {
		if err := m.svcMgr.Stop(rollbackCtx, ServiceName); err != nil {
			return fmt.Errorf("stop service before restore: %w", err)
		}
	}

	binaryRestored := true
	if err := m.fs.RemoveAll(binaryPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		binaryRestored = false
		restoreErrs = append(restoreErrs, fmt.Errorf("remove new binary: %w", err))
	}
	if err := m.fs.Rename(backupPath, binaryPath); err != nil {
		binaryRestored = false
		restoreErrs = append(restoreErrs, fmt.Errorf("restore old binary: %w", err))
	}
	if tempPath != "" {
		if err := m.fs.RemoveAll(tempPath); err != nil {
			restoreErrs = append(restoreErrs, fmt.Errorf("remove temporary binary: %w", err))
		}
	}

	if serviceStopped && binaryRestored {
		if restart {
			if err := m.svcMgr.Start(rollbackCtx, ServiceName); err != nil {
				restoreErrs = append(restoreErrs, fmt.Errorf("restart service: %w", err))
			} else if running, err := m.svcMgr.IsRunning(rollbackCtx, ServiceName); err != nil {
				restoreErrs = append(restoreErrs, fmt.Errorf("confirm restored service running: %w", err))
			} else if !running {
				restoreErrs = append(restoreErrs, errors.New("restored service is not running"))
			}
		} else if running, err := m.svcMgr.IsRunning(rollbackCtx, ServiceName); err != nil {
			restoreErrs = append(restoreErrs, fmt.Errorf("confirm restored service stopped: %w", err))
		} else if running {
			restoreErrs = append(restoreErrs, errors.New("restored service is running"))
		}
	}
	return errors.Join(restoreErrs...)
}
