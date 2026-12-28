package manager

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/heihei0299/mihomo-manage/internal/platform"
	nativescheduler "github.com/heihei0299/mihomo-manage/internal/scheduler"
)

var scheduleFile = filepath.Join(stateDir, "schedule.txt")

type platformScheduler = nativescheduler.Platform

func newLinuxPlatformScheduler(fs FileSystem, cmd CommandRunner) platformScheduler {
	return nativescheduler.NewLinux(fs, cmd)
}

func newWindowsPlatformScheduler(fs FileSystem, cmd CommandRunner) platformScheduler {
	return nativescheduler.NewWindows(fs, cmd, filepath.Join(stateDir, "subscription-update-task.xml"))
}

type nativeScheduleManager struct {
	fs          FileSystem
	platform    platformScheduler
	commandPath string
}

func newScheduleManagerWithPlatform(fs FileSystem, platform platformScheduler, commandPath string) ScheduleManager {
	return &nativeScheduleManager{fs: fs, platform: platform, commandPath: commandPath}
}

func installedManagerPath() string {
	executable, err := os.Executable()
	if err == nil {
		if resolved, resolveErr := filepath.EvalSymlinks(executable); resolveErr == nil {
			executable = resolved
		}
		return platform.ManagerExecutable(executable, runtime.GOOS)
	}
	return platform.ManagerExecutable("", runtime.GOOS)
}

func NewNativeScheduleManager(fs FileSystem, cmd CommandRunner) ScheduleManager {
	commandPath := installedManagerPath()
	switch runtime.GOOS {
	case "linux":
		return newScheduleManagerWithPlatform(fs, newLinuxPlatformScheduler(fs, cmd), commandPath)
	case "windows":
		return newScheduleManagerWithPlatform(fs, newWindowsPlatformScheduler(fs, cmd), commandPath)
	default:
		return newScheduleManagerWithPlatform(fs, unsupportedPlatformScheduler{os: runtime.GOOS}, commandPath)
	}
}

func (m *nativeScheduleManager) SetSchedule(ctx context.Context, interval time.Duration) error {
	installed, err := m.fs.FileExists(binaryPath)
	if err != nil {
		return fmt.Errorf("checking mihomo installation: %w", err)
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	exists, err := m.fs.FileExists(m.commandPath)
	if err != nil {
		return fmt.Errorf("checking manager executable: %w", err)
	}
	if !exists {
		return fmt.Errorf("manager executable not found at %s; install it before enabling scheduled updates", m.commandPath)
	}
	return m.platform.Set(ctx, interval, m.commandPath)
}

func (m *nativeScheduleManager) StopSchedule(ctx context.Context) error {
	if err := m.platform.Stop(ctx); err != nil {
		return err
	}
	return m.fs.WriteFile(scheduleFile, []byte("off"), filePermUserRW)
}

func (m *nativeScheduleManager) ScheduleStatus(ctx context.Context) (time.Duration, bool, error) {
	interval, active, err := m.platform.Status(ctx)
	if err != nil {
		return 0, false, err
	}
	if active {
		return interval, true, nil
	}
	data, readErr := m.fs.ReadFile(scheduleFile)
	if readErr == nil {
		raw := strings.TrimSpace(string(data))
		if raw != "" && raw != "off" {
			seconds, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr == nil && seconds > 0 {
				return 0, false, LegacyScheduleError{Interval: time.Duration(seconds) * time.Second}
			}
		}
	}
	return 0, false, nil
}

// legacyCommandInspector is an optional platform capability. Platforms that can
// read their registered definition report whether it still invokes the command
// whose behavior changed when subscription update stopped applying config.
type legacyCommandInspector interface {
	UsesLegacyUpdateCommand(ctx context.Context) (bool, error)
}

func (m *nativeScheduleManager) ScheduleAdvice(ctx context.Context) (string, error) {
	inspector, ok := m.platform.(legacyCommandInspector)
	if !ok {
		return "", nil
	}
	legacy, err := inspector.UsesLegacyUpdateCommand(ctx)
	if err != nil || !legacy {
		return "", err
	}
	return "the scheduled update still runs 'subscription update', which now only refreshes subscription data; re-run 'subscription schedule --interval <duration>' to apply updates again", nil
}

type unsupportedPlatformScheduler struct{ os string }

func (s unsupportedPlatformScheduler) Set(context.Context, time.Duration, string) error {
	return UnsupportedPlatformError{Feature: "scheduler", GOOS: s.os}
}

func (s unsupportedPlatformScheduler) Stop(context.Context) error {
	return UnsupportedPlatformError{Feature: "scheduler", GOOS: s.os}
}

func (s unsupportedPlatformScheduler) Status(context.Context) (time.Duration, bool, error) {
	return 0, false, UnsupportedPlatformError{Feature: "scheduler", GOOS: s.os}
}
