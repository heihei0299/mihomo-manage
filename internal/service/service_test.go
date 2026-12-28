package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

type commandRecorder struct {
	captured  []cmdCall
	output    string
	cmdErr    error
	responses []commandResponse
	lastCtx   context.Context
}

type cmdCall struct {
	name string
	args []string
}

type commandResponse struct {
	output string
	err    error
}

func (r *commandRecorder) RunCommand(ctx context.Context, name string, args ...string) (string, error) {
	r.lastCtx = ctx
	r.captured = append(r.captured, cmdCall{name, args})
	if len(r.responses) > 0 {
		response := r.responses[0]
		r.responses = r.responses[1:]
		return response.output, response.err
	}
	if r.cmdErr != nil {
		return "inactive", r.cmdErr
	}
	if r.output != "" {
		return r.output, nil
	}
	return "active", nil
}

func (r *commandRecorder) RunCommandIgnoreExit(ctx context.Context, name string, args ...string) (string, error) {
	r.lastCtx = ctx
	r.captured = append(r.captured, cmdCall{name, args})
	if r.output != "" {
		return r.output, nil
	}
	return "inactive", nil
}

func TestManagerPassesContextToCommands(t *testing.T) {
	rec := &commandRecorder{}
	svc := &Manager{cmd: rec, osType: "linux"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := svc.Start(ctx, "mihomo"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if rec.lastCtx != ctx {
		t.Fatal("service command did not receive caller context")
	}
}

func TestManagerIsRunningLinux(t *testing.T) {
	rec := &commandRecorder{output: "active"}
	svc := &Manager{cmd: rec, osType: "linux"}

	running, err := svc.IsRunning(context.Background(), "mihomo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !running {
		t.Error("expected running=true for 'active' output")
	}
	if len(rec.captured) != 1 {
		t.Fatalf("expected 1 command, got %d", len(rec.captured))
	}
	if rec.captured[0].name != "systemctl" {
		t.Errorf("expected systemctl, got %s", rec.captured[0].name)
	}
}

func TestManagerIsNotRunningLinux(t *testing.T) {
	rec := &commandRecorder{cmdErr: fmt.Errorf("exit status 1")}
	svc := &Manager{cmd: rec, osType: "linux"}

	running, err := svc.IsRunning(context.Background(), "mihomo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if running {
		t.Error("expected running=false for 'inactive' output")
	}
}

func TestManagerRegisterLinux(t *testing.T) {
	rec := &commandRecorder{}
	svc := &Manager{cmd: rec, osType: "linux"}

	err := svc.Register(context.Background(), "mihomo", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.captured) != 1 {
		t.Fatalf("expected 1 command, got %d", len(rec.captured))
	}
	if rec.captured[0].name != "systemctl" || rec.captured[0].args[0] != "daemon-reload" {
		t.Errorf("expected systemctl daemon-reload, got %v", rec.captured[0])
	}
}

func TestManagerEnableAutoStartLinux(t *testing.T) {
	rec := &commandRecorder{}
	svc := &Manager{cmd: rec, osType: "linux"}

	err := svc.EnableAutoStart(context.Background(), "mihomo", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.captured) != 1 {
		t.Fatalf("expected 1 command, got %d", len(rec.captured))
	}
	if rec.captured[0].name != "systemctl" || rec.captured[0].args[0] != "enable" {
		t.Errorf("expected systemctl enable, got %v", rec.captured[0])
	}
}

func TestManagerDisableAutoStartLinux(t *testing.T) {
	rec := &commandRecorder{}
	svc := &Manager{cmd: rec, osType: "linux"}

	err := svc.DisableAutoStart(context.Background(), "mihomo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.captured) != 1 {
		t.Fatalf("expected 1 command, got %d", len(rec.captured))
	}
	if rec.captured[0].name != "systemctl" || rec.captured[0].args[0] != "disable" {
		t.Errorf("expected systemctl disable, got %v", rec.captured[0])
	}
}

func TestManagerAutoStartEnabledLinux(t *testing.T) {
	tests := []struct {
		name     string
		output   string
		expected bool
	}{
		{"enabled", "enabled", true},
		{"disabled", "disabled", false},
		{"error", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &commandRecorder{output: tt.output}
			svc := &Manager{cmd: rec, osType: "linux"}
			enabled, err := svc.AutoStartEnabled(context.Background(), "mihomo")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if enabled != tt.expected {
				t.Errorf("expected %v, got %v", tt.expected, enabled)
			}
		})
	}
}

func TestManagerUnregisterLinux(t *testing.T) {
	rec := &commandRecorder{}
	svc := &Manager{cmd: rec, osType: "linux"}

	err := svc.Unregister(context.Background(), "mihomo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rec.captured) != 1 {
		t.Fatalf("expected 1 command, got %d", len(rec.captured))
	}
	if rec.captured[0].name != "systemctl" || rec.captured[0].args[0] != "disable" {
		t.Errorf("expected systemctl disable, got %v", rec.captured[0])
	}
}

func TestManagerStartStopRestartLinux(t *testing.T) {
	tests := []struct {
		name     string
		fn       func(*Manager) error
		expected string
	}{
		{"start", func(s *Manager) error { return s.Start(context.Background(), "mihomo") }, "start"},
		{"stop", func(s *Manager) error { return s.Stop(context.Background(), "mihomo") }, "stop"},
		{"restart", func(s *Manager) error { return s.Restart(context.Background(), "mihomo") }, "restart"},
		{"reload", func(s *Manager) error { return s.Reload(context.Background(), "mihomo") }, "reload"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &commandRecorder{}
			svc := &Manager{cmd: rec, osType: "linux"}

			if err := tt.fn(svc); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(rec.captured) != 1 {
				t.Fatalf("expected 1 command, got %d", len(rec.captured))
			}
			if rec.captured[0].name != "systemctl" || rec.captured[0].args[0] != tt.expected {
				t.Errorf("expected systemctl %s, got %v", tt.expected, rec.captured[0])
			}
		})
	}
}

func TestManagerUnsupportedOS(t *testing.T) {
	rec := &commandRecorder{}
	svc := &Manager{cmd: rec, osType: "darwin"}

	_, err := svc.IsRunning(context.Background(), "mihomo")
	if err == nil {
		t.Error("expected error for unsupported OS")
	}
	var unsupported platform.UnsupportedPlatformError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error = %v, want UnsupportedPlatformError", err)
	}
	if unsupported.Feature != "service" || unsupported.GOOS != "darwin" {
		t.Fatalf("unsupported error = %+v", unsupported)
	}
}

func TestServiceUnitPathsAndContent(t *testing.T) {
	linuxPath, err := UnitPathFor("linux")
	if err != nil || linuxPath != "/etc/systemd/system/mihomo.service" {
		t.Fatalf("linux unit path = %q, %v", linuxPath, err)
	}
	paths := RegistrationPaths("linux")
	if len(paths) != 2 || paths[1] != "/etc/systemd/system/multi-user.target.wants/mihomo.service" {
		t.Fatalf("linux registration paths = %v", paths)
	}
	content, err := UnitContentFor("linux", true)
	if err != nil || !strings.Contains(string(content), "ExecStart=/opt/mihomo/bin/mihomo") {
		t.Fatalf("linux unit content = %q, %v", content, err)
	}
	winPath, err := UnitPathFor("windows")
	if err != nil || !strings.HasSuffix(winPath, "mihomo-service.json") {
		t.Fatalf("windows unit path = %q, %v", winPath, err)
	}
	if _, err := UnitPathFor("plan9"); err == nil {
		t.Fatal("unsupported platform unit path should fail")
	}
}
