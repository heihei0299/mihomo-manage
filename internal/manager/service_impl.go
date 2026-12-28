package manager

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"github.com/heihei0299/mihomo-manage/internal/service"
)

func looksLikeVersion(s string) bool {
	if len(s) < 2 {
		return false
	}
	if s[0] != 'v' && s[0] != 'V' {
		return false
	}
	return s[1] >= '0' && s[1] <= '9'
}

func parseVersion(ctx context.Context, cmd CommandRunner, binaryPath string) (string, error) {
	out, err := cmd.RunCommand(ctx, binaryPath, "-v")
	if err != nil {
		return "", err
	}
	parts := strings.Fields(out)
	for _, p := range parts {
		if looksLikeVersion(p) {
			return p, nil
		}
	}
	return out, nil
}

type serviceController struct {
	fs             FileSystem
	cmd            CommandRunner
	svcMgr         ServiceRuntime
	validateConfig func(context.Context) error
}

func NewServiceControl(fs FileSystem, cmd CommandRunner, svcMgr ServiceRuntime, validateConfig func(context.Context) error) ServiceControl {
	if validateConfig == nil {
		panic("manager: config validation function is required")
	}
	return &serviceController{fs: fs, cmd: cmd, svcMgr: svcMgr, validateConfig: validateConfig}
}

func (m *serviceController) installed() (bool, error) {
	installed, err := m.fs.FileExists(binaryPath)
	if err != nil {
		return false, fmt.Errorf("checking mihomo installation: %w", err)
	}
	return installed, nil
}

func (m *serviceController) Status(ctx context.Context) (*Status, error) {
	installed, err := m.installed()
	if err != nil {
		return nil, err
	}
	if !installed {
		return &Status{
			Installed:     false,
			InstanceState: Stopped,
		}, nil
	}

	running, err := m.svcMgr.IsRunning(ctx, ServiceName)
	if err != nil {
		return nil, err
	}

	state := Stopped
	if running {
		state = Running
	}

	version, versionErr := parseVersion(ctx, m.cmd, binaryPath)
	if versionErr != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	autostart, err := m.svcMgr.AutoStartEnabled(ctx, ServiceName)
	if err != nil {
		return nil, err
	}

	return &Status{
		Installed:        true,
		InstanceState:    state,
		Version:          version,
		AutoStartEnabled: autostart,
	}, nil
}

func (m *serviceController) SetAutoStart(ctx context.Context, enabled bool) error {
	installed, err := m.installed()
	if err != nil {
		return err
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	svcPath, err := service.UnitPathFor(runtime.GOOS)
	if err != nil {
		return err
	}
	if enabled {
		return m.svcMgr.EnableAutoStart(ctx, ServiceName, svcPath)
	}
	return m.svcMgr.DisableAutoStart(ctx, ServiceName)
}

func (m *serviceController) Start(ctx context.Context) error {
	if err := m.validateConfig(ctx); err != nil {
		return err
	}
	installed, err := m.installed()
	if err != nil {
		return err
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	running, err := m.svcMgr.IsRunning(ctx, ServiceName)
	if err != nil {
		return err
	}
	if running {
		return ErrMihomoAlreadyRunning
	}
	return m.svcMgr.Start(ctx, ServiceName)
}

func (m *serviceController) Stop(ctx context.Context) error {
	installed, err := m.installed()
	if err != nil {
		return err
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	running, err := m.svcMgr.IsRunning(ctx, ServiceName)
	if err != nil {
		return err
	}
	if !running {
		return ErrMihomoNotRunning
	}
	return m.svcMgr.Stop(ctx, ServiceName)
}

func (m *serviceController) Restart(ctx context.Context) error {
	if err := m.validateConfig(ctx); err != nil {
		return err
	}
	installed, err := m.installed()
	if err != nil {
		return err
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	return m.svcMgr.Restart(ctx, ServiceName)
}

func (m *serviceController) Reload(ctx context.Context) error {
	installed, err := m.installed()
	if err != nil {
		return err
	}
	if !installed {
		return ErrMihomoNotInstalled
	}
	running, err := m.svcMgr.IsRunning(ctx, ServiceName)
	if err != nil {
		return err
	}
	if !running {
		return ErrMihomoNotRunning
	}
	return m.svcMgr.Reload(ctx, ServiceName)
}
