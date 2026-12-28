package manager

import (
	"path/filepath"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/lock"
)

const configUpdateLockWait = 2 * time.Second

func NewFileConfigUpdateLock(applyOwner func(string) error) ConfigUpdateLock {
	return lock.NewFile(subscriptionUpdateLockFile, fallbackLockPath(), configUpdateLockWait, ErrConfigUpdateBusy, applyOwner)
}

func NewFileInstanceOperationLock(applyOwner func(string) error) OperationLock {
	return lock.NewFile(instanceOperationLockFile, fallbackLockPath(), configUpdateLockWait, ErrInstanceBusy, applyOwner)
}

// EnsureInstanceOperationLock creates the platform lock with the permissions
// unprivileged runs need to open it. Linux keeps the lock under /run, which only
// an elevated process can create after a reboot.
func EnsureInstanceOperationLock(applyOwner func(string) error) error {
	return lock.EnsureFile(instanceOperationLockFile, applyOwner)
}

func fallbackLockPath() string {
	return filepath.Join(stateDir, "instance.lock")
}
