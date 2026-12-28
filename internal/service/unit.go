package service

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"runtime"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

// ServiceName is the canonical host service name.
const ServiceName = "mihomo"

// ErrServiceTargetExists reports an unrelated service registered under the
// requested name.
var ErrServiceTargetExists = errors.New("service target already exists")

// serviceRegistrationPaths lists the files the manager registers for the
// service: the unit itself and, on Linux, the enablement symlink systemctl
// creates next to it.
func RegistrationPaths(goos string) []string {
	if goos == "" {
		goos = runtime.GOOS
	}
	unit, err := UnitPathFor(goos)
	if err != nil {
		return nil
	}
	if goos != "linux" {
		return []string{unit}
	}
	wants := filepath.Join(filepath.Dir(unit), "multi-user.target.wants", ServiceName+".service")
	return []string{unit, wants}
}

func UnitPathFor(goos string) (string, error) {
	switch goos {
	case "linux":
		return "/etc/systemd/system/" + ServiceName + ".service", nil
	case "windows":
		_, managerRoot, _ := platform.StoragePaths(goos)
		return filepath.Join(managerRoot, "mihomo-service.json"), nil
	default:
		return "", platform.UnsupportedPlatformError{Feature: "service", GOOS: goos}
	}
}

func UnitContentFor(goos string, autoStart bool) ([]byte, error) {
	if _, err := UnitPathFor(goos); err != nil {
		return nil, err
	}
	if goos == "windows" {
		return []byte(fmt.Sprintf("{\"name\":%q}\n", ServiceName)), nil
	}
	installRoot, _, _ := platform.StoragePaths(goos)
	binary := path.Join(installRoot, "bin", platform.CoreExecutableName(goos))
	config := path.Join(installRoot, "etc")
	return []byte(fmt.Sprintf(`[Unit]
Description=mihomo (Clash Meta) proxy
After=network.target

[Service]
Type=simple
ExecStart=%s -d %s
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
`, binary, config)), nil
}
