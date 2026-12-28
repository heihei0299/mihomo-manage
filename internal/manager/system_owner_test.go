package manager

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/service"
)

func rootsCover(roots []string, path string) bool {
	clean := filepath.Clean(path)
	for _, root := range roots {
		cleanRoot := filepath.Clean(root)
		if clean == cleanRoot || strings.HasPrefix(clean, cleanRoot+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func TestUserOwnedPathsCoverTheInstallation(t *testing.T) {
	paths := UserOwnedPaths()
	for _, want := range []string{
		installRoot,
		managerRoot,
		filepath.Dir(instanceOperationLockFile),
		binaryPath,
		backupDir,
		configDir,
		stateDir,
	} {
		if !rootsCover(paths, want) {
			t.Errorf("%s must belong to the invoking user; UserOwnedPaths() = %v", want, paths)
		}
	}
	if unit, err := service.UnitPathFor(runtime.GOOS); err == nil && !rootsCover(paths, unit) {
		t.Errorf("service unit %s must belong to the invoking user; UserOwnedPaths() = %v", unit, paths)
	}
	for _, outside := range []string{"/etc/passwd", "/usr/bin/mihomo", "/etc/systemd/system/other.service"} {
		if rootsCover(paths, outside) {
			t.Errorf("%s must stay root-owned, but UserOwnedPaths() covers it", outside)
		}
	}
}
