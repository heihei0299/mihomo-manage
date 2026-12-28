// Package service translates manager service operations into systemd and
// Service Control Manager commands and host-service glue.
package service

import (
	"context"
	"runtime"

	"github.com/heihei0299/mihomo-manage/internal/platform"
)

// CommandRunner is the command-execution seam the service adapters need.
type CommandRunner interface {
	RunCommand(ctx context.Context, name string, args ...string) (string, error)
	RunCommandIgnoreExit(ctx context.Context, name string, args ...string) (string, error)
}

type osStrategy interface {
	isActive(ctx context.Context, name string) (bool, error)
	enable(ctx context.Context, name, serviceFilePath string) error
	disable(ctx context.Context, name string) error
	start(ctx context.Context, name string) error
	stop(ctx context.Context, name string) error
	restart(ctx context.Context, name string) error
	reload(ctx context.Context, name string) error
	isEnabled(ctx context.Context, name string) (bool, error)
	enableAutoStart(ctx context.Context, name, serviceFilePath string) error
	disableAutoStart(ctx context.Context, name string) error
}

func strategyFor(cmd CommandRunner, os string) osStrategy {
	switch os {
	case "linux":
		return linuxSystemctl{cmd: cmd}
	case "windows":
		return newWindowsServiceStrategy()
	default:
		return nil
	}
}

func (s *Manager) goos() string {
	if s.osType != "" {
		return s.osType
	}
	return runtime.GOOS
}

func (s *Manager) strategy() (osStrategy, error) {
	strat := strategyFor(s.cmd, s.goos())
	if strat == nil {
		return nil, platform.UnsupportedPlatformError{Feature: "service", GOOS: s.goos()}
	}
	return strat, nil
}

// Manager talks to the host service manager (systemd on Linux, Service
// Control Manager on Windows). It owns no manager semantics beyond
// interpreting platform state and translating operations to commands.
type Manager struct {
	cmd    CommandRunner
	osType string
}

func NewManager(cmd CommandRunner) *Manager {
	return &Manager{cmd: cmd}
}

// CheckRegistrationTarget prevents installation from taking ownership of an
// unrelated Windows service with the same name, including a stopped service.
func (s *Manager) CheckRegistrationTarget(ctx context.Context, name string) error {
	if s.goos() == "windows" {
		return checkWindowsServiceTarget(ctx, name)
	}
	return nil
}

func (s *Manager) EnableAutoStart(ctx context.Context, name, serviceFilePath string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error {
		return strat.enableAutoStart(ctx, name, serviceFilePath)
	})
}

func (s *Manager) DisableAutoStart(ctx context.Context, name string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.disableAutoStart(ctx, name) })
}

func (s *Manager) AutoStartEnabled(ctx context.Context, name string) (bool, error) {
	strat, err := s.strategy()
	if err != nil {
		return false, err
	}
	return strat.isEnabled(ctx, name)
}

func (s *Manager) withStrategy(ctx context.Context, f func(context.Context, osStrategy) error) error {
	strat, err := s.strategy()
	if err != nil {
		return err
	}
	return f(ctx, strat)
}

func (s *Manager) IsRunning(ctx context.Context, name string) (bool, error) {
	strat, err := s.strategy()
	if err != nil {
		return false, err
	}
	return strat.isActive(ctx, name)
}

func (s *Manager) Register(ctx context.Context, name, serviceFilePath string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.enable(ctx, name, serviceFilePath) })
}

func (s *Manager) Unregister(ctx context.Context, name string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.disable(ctx, name) })
}

func (s *Manager) Start(ctx context.Context, name string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.start(ctx, name) })
}

func (s *Manager) Stop(ctx context.Context, name string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.stop(ctx, name) })
}

func (s *Manager) Restart(ctx context.Context, name string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.restart(ctx, name) })
}

func (s *Manager) Reload(ctx context.Context, name string) error {
	return s.withStrategy(ctx, func(ctx context.Context, strat osStrategy) error { return strat.reload(ctx, name) })
}
