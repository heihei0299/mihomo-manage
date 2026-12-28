package platform

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestStoragePathsMatchPlatformLayout(t *testing.T) {
	t.Setenv("ProgramData", "")
	installRoot, managerRoot, lockFile := StoragePaths(runtime.GOOS)
	switch runtime.GOOS {
	case "linux":
		if installRoot != "/opt/mihomo" || managerRoot != "/opt/mihomo-manager" || lockFile != "/run/mihomo-manager/instance.lock" {
			t.Fatalf("linux paths = %q %q %q", installRoot, managerRoot, lockFile)
		}
	case "windows":
		root := `C:\ProgramData`
		install, manager, _ := StoragePaths("windows")
		if install != filepath.Join(root, "mihomo") || manager != filepath.Join(root, "mihomo-manager") {
			t.Fatalf("windows paths = %q %q", install, manager)
		}
	}
	if a, b, c := StoragePaths("plan9"); a != "" || b != "" || c != "" {
		t.Fatalf("unsupported paths = %q %q %q", a, b, c)
	}
}

func TestCoreExecutableName(t *testing.T) {
	if got := CoreExecutableName("windows"); got != "mihomo.exe" {
		t.Fatalf("windows executable = %q", got)
	}
	if got := CoreExecutableName("linux"); got != "mihomo" {
		t.Fatalf("linux executable = %q", got)
	}
}

func TestManagerExecutable(t *testing.T) {
	for _, want := range []string{"/usr/bin/mihomo-manager", "/usr/local/bin/mihomo-manager", "/opt/mihomo-manager/bin/mihomo-manager"} {
		if got := ManagerExecutable(want, "linux"); got != want {
			t.Errorf("ManagerExecutable(%q, linux) = %q", want, got)
		}
	}
	if got := ManagerExecutable("/tmp/mihomo-manager", "linux"); got != "/usr/local/bin/mihomo-manager" {
		t.Errorf("ManagerExecutable fallback = %q", got)
	}
	if got := ManagerExecutable(`C:\tools\mihomo-manager.exe`, "windows"); got != `C:\tools\mihomo-manager.exe` {
		t.Errorf("ManagerExecutable windows candidate = %q", got)
	}
	t.Setenv("ProgramFiles", `D:\Program Files`)
	if got := ManagerExecutable("", "windows"); got != filepath.Join(`D:\Program Files`, "mihomo-manager", "mihomo-manager.exe") {
		t.Errorf("ManagerExecutable windows default = %q", got)
	}
}
