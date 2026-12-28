//go:build !linux && !windows

package lock

import (
	"os"
	"runtime"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

func lockOperationFile(*os.File) error {
	return platform.UnsupportedPlatformError{Feature: "instance lock", GOOS: runtime.GOOS}
}
func unlockOperationFile(*os.File) error { return nil }
func operationLockBusy(error) bool       { return false }
