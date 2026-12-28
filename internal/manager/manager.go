// Package manager owns caller-facing mihomo instance semantics: the role
// contracts, config lifecycle, install/upgrade/uninstall orchestration, service
// control, and schedule orchestration. Platform mechanics live in leaf packages
// below it.
package manager

import (
	"context"

	"github.com/heihei0299/mihomo-manage/internal/release"
	"github.com/heihei0299/mihomo-manage/internal/service"
)

type InstanceState int

const (
	Stopped InstanceState = iota
	Running
	Upgrading
)

func (s InstanceState) String() string {
	switch s {
	case Stopped:
		return "stopped"
	case Running:
		return "running"
	case Upgrading:
		return "upgrading"
	default:
		return "unknown"
	}
}

type InstallationPhase int

const (
	PhaseFetch InstallationPhase = iota
	PhaseDeploy
	PhaseBootstrap
	PhaseRegister
	PhaseEnableAutoStart
	PhaseStart
	PhaseUpgradeCheck
	PhaseUpgradeFetch
	PhaseUpgradeStop
	PhaseUpgradeReplace
	PhaseUpgradeStart
	PhaseUninstallStop
	PhaseUninstallDeregister
	PhaseUninstallCleanup
)

func (p InstallationPhase) String() string {
	switch p {
	case PhaseFetch:
		return "fetch"
	case PhaseDeploy:
		return "deploy"
	case PhaseBootstrap:
		return "bootstrap"
	case PhaseRegister:
		return "register"
	case PhaseEnableAutoStart:
		return "enable-auto-start"
	case PhaseStart:
		return "start"
	case PhaseUpgradeCheck:
		return "check"
	case PhaseUpgradeFetch:
		return "fetch"
	case PhaseUpgradeStop:
		return "stop"
	case PhaseUpgradeReplace:
		return "replace"
	case PhaseUpgradeStart:
		return "start"
	case PhaseUninstallStop:
		return "stop"
	case PhaseUninstallDeregister:
		return "deregister"
	case PhaseUninstallCleanup:
		return "cleanup"
	default:
		return "unknown"
	}
}

type ProgressEvent struct {
	Phase   InstallationPhase
	Message string
	Error   error
}

type ProgressCallback func(ProgressEvent)

type VersionInfo = release.Version

// ReleaseSource is the release retrieval seam shared with internal/release.
type ReleaseSource = release.Source

type Status struct {
	InstanceState    InstanceState
	Installed        bool
	Version          string
	AutoStartEnabled bool
}

// OperationLock serializes side effects on one managed instance across processes.
type OperationLock interface {
	Acquire(ctx context.Context) (release func(), err error)
}

// ServiceRuntime is the service-process and auto-start surface consumed by
// ServiceControl. It intentionally excludes install-time registration.
type ServiceRuntime interface {
	IsRunning(ctx context.Context, name string) (bool, error)
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Restart(ctx context.Context, name string) error
	Reload(ctx context.Context, name string) error
	EnableAutoStart(ctx context.Context, name, serviceFilePath string) error
	DisableAutoStart(ctx context.Context, name string) error
	AutoStartEnabled(ctx context.Context, name string) (bool, error)
}

// LifecycleService is the install-time service surface consumed by
// LifecycleManager. It intentionally excludes runtime-only operations.
type LifecycleService interface {
	IsRunning(ctx context.Context, name string) (bool, error)
	Register(ctx context.Context, name, serviceFilePath string) error
	Unregister(ctx context.Context, name string) error
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	EnableAutoStart(ctx context.Context, name, serviceFilePath string) error
}

func NewConfigValidator(runner CommandRunner) ConfigValidator {
	if runner == nil {
		panic("manager: command runner is required")
	}
	return &configValidator{cmd: runner}
}

const ServiceName = service.ServiceName
