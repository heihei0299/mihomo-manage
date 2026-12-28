package manager

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/heihei0299/mihomo-manage/internal/service"
)

// rollbackInstall defines the install recovery boundary.
//
// State contract:
//
//	pre-deploy failure       -> no rollback-owned state exists
//	post-deploy failure      -> stop/unregister service and remove deployed files
//	rollback step failure    -> preserve both the primary failure and rollback failure
//	canceled caller context  -> rollback still runs with context.WithoutCancel
//
// Keep this contract aligned with the lifecycle rollback behavior tests.
func (m *lifecycleManager) rollbackInstall(ctx context.Context, phase string, err error) error {
	rollbackCtx := context.WithoutCancel(ctx)
	var rollbackErrs []error
	if rollbackErr := m.svcMgr.Stop(rollbackCtx, ServiceName); rollbackErr != nil {
		rollbackErrs = append(rollbackErrs, fmt.Errorf("stop service: %w", rollbackErr))
	}
	if rollbackErr := m.svcMgr.Unregister(rollbackCtx, ServiceName); rollbackErr != nil {
		rollbackErrs = append(rollbackErrs, fmt.Errorf("unregister service: %w", rollbackErr))
	}
	if rollbackErr := m.fs.RemoveAll(binaryPath); rollbackErr != nil {
		rollbackErrs = append(rollbackErrs, fmt.Errorf("remove binary: %w", rollbackErr))
	}
	if rollbackErr := m.fs.RemoveAll(configDir); rollbackErr != nil {
		rollbackErrs = append(rollbackErrs, fmt.Errorf("remove config: %w", rollbackErr))
	}
	if unitPath, unitErr := service.UnitPathFor(runtime.GOOS); unitErr == nil {
		if rollbackErr := m.fs.RemoveAll(unitPath); rollbackErr != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("remove service unit: %w", rollbackErr))
		}
	}
	failure := fmt.Errorf("install failed at %s: %w", phase, err)
	if rollbackErr := errors.Join(rollbackErrs...); rollbackErr != nil {
		return errors.Join(failure, fmt.Errorf("rollback failed: %w", rollbackErr))
	}
	return failure
}

type registrationTargetChecker interface {
	CheckRegistrationTarget(context.Context, string) error
}

// acquireInstall takes the instance lock and verifies every precondition both
// install entry points share. It releases the lock itself when a precondition
// fails, so callers only need to defer release on success.
func (m *lifecycleManager) acquireInstall(ctx context.Context) (func(), error) {
	release, err := m.lock.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			release()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.recoverUpgradeTransaction(ctx); err != nil {
		return nil, fmt.Errorf("recovering interrupted upgrade: %w", err)
	}
	if _, err := service.UnitPathFor(runtime.GOOS); err != nil {
		return nil, err
	}
	if err := m.ensureInstallTargetAvailable(); err != nil {
		return nil, err
	}
	if checker, ok := m.svcMgr.(registrationTargetChecker); ok {
		if err := checker.CheckRegistrationTarget(ctx, ServiceName); err != nil {
			if errors.Is(err, service.ErrServiceTargetExists) {
				return nil, ErrMihomoAlreadyInstalled
			}
			return nil, err
		}
	}
	ok = true
	return release, nil
}

func (m *lifecycleManager) Install(ctx context.Context, version string, autoStart bool, onProgress ProgressCallback) error {
	release, err := m.acquireInstall(ctx)
	if err != nil {
		return err
	}
	defer release()
	if version == "latest" {
		if resolved, err := m.resolveVersion(ctx, version); err == nil {
			version = resolved
		}
	}
	tempPath, err := m.downloadAndDecompress(ctx, version, onProgress, PhaseFetch, PhaseFetch)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return withCleanupError(err, m.fs, tempPath)
	}
	if err := m.installBinary(ctx, tempPath, autoStart, onProgress); err != nil {
		return withCleanupError(err, m.fs, tempPath)
	}
	return nil
}

func (m *lifecycleManager) InstallFromLocal(ctx context.Context, localPath string, autoStart bool, onProgress ProgressCallback) error {
	release, err := m.acquireInstall(ctx)
	if err != nil {
		return err
	}
	defer release()
	tempPath, err := m.resolveLocalBinary(ctx, localPath)
	if err != nil {
		return fmt.Errorf("local binary: %w", err)
	}
	installErr := m.installBinary(ctx, tempPath, autoStart, onProgress)
	if tempPath == localPath {
		return installErr
	}
	if cleanupErr := m.fs.RemoveAll(tempPath); cleanupErr != nil {
		if installErr != nil {
			return errors.Join(installErr, fmt.Errorf("cleanup local binary: %w", cleanupErr))
		}
		return fmt.Errorf("cleanup local binary: %w", cleanupErr)
	}
	return installErr
}

func (m *lifecycleManager) resolveLocalBinary(ctx context.Context, localPath string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.HasSuffix(strings.ToLower(localPath), ".gz") || strings.HasSuffix(strings.ToLower(localPath), ".zip") {
		tempPath := binaryPath + ".tmp.local"
		if err := m.fs.MkdirAll(filepath.Dir(tempPath), filePermUserRWX); err != nil {
			return "", fmt.Errorf("creating local binary directory: %w", err)
		}
		if err := m.decompressRelease(localPath, tempPath); err != nil {
			return "", withCleanupError(err, m.fs, tempPath)
		}
		if err := ctx.Err(); err != nil {
			return "", withCleanupError(err, m.fs, tempPath)
		}
		return tempPath, nil
	}
	exists, err := m.fs.FileExists(localPath)
	if err != nil {
		return "", fmt.Errorf("checking local binary: %w", err)
	}
	if !exists {
		return "", fmt.Errorf("file not found: %s", localPath)
	}
	data, err := m.fs.ReadFile(localPath)
	if err != nil {
		return "", fmt.Errorf("reading local binary: %w", err)
	}
	tempPath := binaryPath + ".tmp.local"
	if err := m.fs.MkdirAll(filepath.Dir(tempPath), filePermUserRWX); err != nil {
		return "", fmt.Errorf("creating local binary directory: %w", err)
	}
	if err := m.fs.WriteFile(tempPath, data, filePermUserRWX); err != nil {
		return "", withCleanupError(fmt.Errorf("staging local binary: %w", err), m.fs, tempPath)
	}
	if err := ctx.Err(); err != nil {
		return "", withCleanupError(err, m.fs, tempPath)
	}
	return tempPath, nil
}

func (m *lifecycleManager) installBinary(ctx context.Context, binarySrc string, autoStart bool, onProgress ProgressCallback) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	svcPath, err := service.UnitPathFor(runtime.GOOS)
	if err != nil {
		return err
	}
	svcContent, err := service.UnitContentFor(runtime.GOOS, autoStart)
	if err != nil {
		return err
	}
	if err := m.ensureInstallTargetAvailable(); err != nil {
		return err
	}
	if err := m.fs.MkdirAll(filepath.Dir(binaryPath), filePermUserRWX); err != nil {
		return fmt.Errorf("creating binary directory: %w", err)
	}
	onProgress(ProgressEvent{Phase: PhaseDeploy, Message: "Deploying binary"})
	if err := m.fs.Rename(binarySrc, binaryPath); err != nil {
		return fmt.Errorf("deploy rename: %w", err)
	}
	onProgress(ProgressEvent{Phase: PhaseDeploy, Message: "Binary deployed"})
	if err := ctx.Err(); err != nil {
		return m.rollbackInstall(ctx, "deploy", err)
	}

	onProgress(ProgressEvent{Phase: PhaseBootstrap, Message: "Creating directories"})
	if err := m.fs.MkdirAll(configDir, dirPermPrivate); err != nil {
		return m.rollbackInstall(ctx, "bootstrap mkdir config", err)
	}
	if err := m.fs.MkdirAll(stateDir, dirPermPrivate); err != nil {
		return m.rollbackInstall(ctx, "bootstrap mkdir state", err)
	}
	if err := m.fs.Chmod(stateDir, dirPermPrivate); err != nil {
		return m.rollbackInstall(ctx, "secure state directory", err)
	}
	if err := m.fs.WriteFile(OverrideFilePath, []byte(defaultOverride), filePermPrivateRW); err != nil {
		return m.rollbackInstall(ctx, "bootstrap template", err)
	}
	if err := m.fs.WriteFile(configYAML, []byte(defaultConfig), filePermPrivateRW); err != nil {
		return m.rollbackInstall(ctx, "bootstrap config", err)
	}
	if err := m.fs.WriteFile(svcPath, svcContent, filePermUserRW); err != nil {
		return m.rollbackInstall(ctx, "bootstrap service unit", err)
	}
	onProgress(ProgressEvent{Phase: PhaseBootstrap, Message: "Config files created"})
	if err := ctx.Err(); err != nil {
		return m.rollbackInstall(ctx, "bootstrap", err)
	}

	onProgress(ProgressEvent{Phase: PhaseRegister, Message: "Registering system service"})
	if err := m.svcMgr.Register(ctx, ServiceName, svcPath); err != nil {
		return m.rollbackInstall(ctx, "service register", err)
	}
	onProgress(ProgressEvent{Phase: PhaseRegister, Message: "Service registered"})
	if err := ctx.Err(); err != nil {
		return m.rollbackInstall(ctx, "service register", err)
	}

	if autoStart {
		onProgress(ProgressEvent{Phase: PhaseEnableAutoStart, Message: "Enabling auto-start"})
		if err := m.svcMgr.EnableAutoStart(ctx, ServiceName, svcPath); err != nil {
			return m.rollbackInstall(ctx, "enable auto-start", err)
		}
		onProgress(ProgressEvent{Phase: PhaseEnableAutoStart, Message: "Auto-start enabled"})
		if err := ctx.Err(); err != nil {
			return m.rollbackInstall(ctx, "enable auto-start", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return m.rollbackInstall(ctx, "before start", err)
	}

	onProgress(ProgressEvent{Phase: PhaseStart, Message: "Starting mihomo"})
	if err := m.svcMgr.Start(ctx, ServiceName); err != nil {
		return m.rollbackInstall(ctx, "service start", err)
	}
	if err := ctx.Err(); err != nil {
		return m.rollbackInstall(ctx, "after service start", err)
	}
	onProgress(ProgressEvent{Phase: PhaseStart, Message: "mihomo is running"})

	return nil
}
