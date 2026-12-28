package manager

import (
	"path/filepath"
	"runtime"

	"github.com/heihei0299/mihomo-manage/internal/platform"
	"github.com/heihei0299/mihomo-manage/internal/scheduler"
	"github.com/heihei0299/mihomo-manage/internal/service"
)

const (
	filePermUserRW    = platform.FilePermUserRW
	filePermUserRWX   = platform.FilePermUserRWX
	filePermPrivateRW = platform.FilePermPrivateRW
	dirPermPrivate    = platform.DirPermPrivate
)

func platformStoragePaths() (string, string, string) {
	return platform.StoragePaths(runtime.GOOS)
}

func coreExecutableName() string {
	return platform.CoreExecutableName(runtime.GOOS)
}

var (
	installRoot, managerRoot, instanceOperationLockFile = platformStoragePaths()

	binaryPath             = filepath.Join(installRoot, "bin", coreExecutableName())
	configDir              = filepath.Join(installRoot, "etc")
	OverrideFilePath       = filepath.Join(configDir, "override.yaml")
	RoutingRulesPath       = filepath.Join(configDir, "rules.txt")
	configYAML             = filepath.Join(configDir, "config.yaml")
	stateDir               = filepath.Join(managerRoot, "state")
	backupDir              = filepath.Join(managerRoot, "backups")
	ServiceLogPath         = filepath.Join(managerRoot, "logs", "mihomo.log")
	subscriptionDataFile   = filepath.Join(stateDir, "subscription-data.txt")
	subscriptionURLFile    = filepath.Join(stateDir, "subscription-url.txt")
	subscriptionSourceFile = filepath.Join(stateDir, "subscription-source.txt")
	// This inode must survive uninstall; config and lifecycle share this lock.
	subscriptionUpdateLockFile = instanceOperationLockFile
	configApplyStatusFile      = filepath.Join(stateDir, "config-apply-status.json")
	configApplyTransactionFile = filepath.Join(stateDir, "config-apply-transaction.json")
)

// OwnerRecordPath is where the manager remembers which user owns the user
// data trees, so runs that start as plain root (the systemd update timer,
// cron) hand new files to that user instead of leaving them root-owned.
func OwnerRecordPath() string {
	return filepath.Join(stateDir, "owner")
}

// UserOwnedPaths lists every path the manager hands to the invoking user: both
// managed trees, the runtime lock, and the service units registered for them.
// The whole installation belongs to that user so nothing under it needs root to
// edit.
func UserOwnedPaths() []string {
	paths := []string{
		installRoot,
		managerRoot,
		filepath.Dir(instanceOperationLockFile),
	}
	paths = append(paths, service.RegistrationPaths(runtime.GOOS)...)
	paths = append(paths, scheduler.UnitPaths()...)
	return paths
}
