package platform

import (
	"os"
	"path"
	"path/filepath"
)

// StoragePaths returns the managed install root, manager root, and instance
// lock path for goos. Unsupported platforms return empty strings.
func StoragePaths(goos string) (installRoot, managerRoot, lockFile string) {
	switch goos {
	case "linux":
		return "/opt/mihomo", "/opt/mihomo-manager", "/run/mihomo-manager/instance.lock"
	case "windows":
		root := os.Getenv("ProgramData")
		if root == "" {
			root = `C:\ProgramData`
		}
		return filepath.Join(root, "mihomo"), filepath.Join(root, "mihomo-manager"), filepath.Join(root, "mihomo-manager-locks", "instance.lock")
	default:
		return "", "", ""
	}
}

// CoreExecutableName returns the mihomo binary filename for goos.
func CoreExecutableName(goos string) string {
	if goos == "windows" {
		return "mihomo.exe"
	}
	return "mihomo"
}

// ManagerExecutable selects the stable installed manager path for goos from a
// candidate executable path. Unrecognized Linux locations fall back to the
// release install path.
func ManagerExecutable(executable, goos string) string {
	if goos == "windows" {
		if executable != "" {
			return filepath.Clean(executable)
		}
		root := os.Getenv("ProgramFiles")
		if root == "" {
			root = `C:\Program Files`
		}
		return filepath.Join(root, "mihomo-manager", "mihomo-manager.exe")
	}
	const releasePath = "/usr/local/bin/mihomo-manager"
	switch cleaned := path.Clean(executable); cleaned {
	case releasePath, "/usr/bin/mihomo-manager", "/opt/mihomo-manager/bin/mihomo-manager":
		return cleaned
	default:
		return releasePath
	}
}
