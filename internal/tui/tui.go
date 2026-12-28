// Package tui renders the interactive terminal interface over the same manager
// role interfaces the CLI uses.
package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/heihei0299/mihomo-manage/internal/editor"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

type viewMode int

const (
	modeStatus viewMode = iota
	modeConfirmUninstall
	modeChooseVersion
	modeConfig
	modeSchedule
	modeHelp
)

type configTab int

const (
	configTabSubscription configTab = iota
	configTabOverride
	configTabPreview
)

type action int

const (
	actNone action = iota
	actStart
	actStop
	actRestart
	actReload
	actInstall
	actUpgrade
	actUninstall
	actAutostartOn
	actAutostartOff
	actApplyConfig
)

type actionDef struct {
	enabled func(*manager.Status) bool
}

var (
	installedStopped = func(s *manager.Status) bool { return s != nil && s.Installed && s.InstanceState == manager.Stopped }
	installedRunning = func(s *manager.Status) bool { return s != nil && s.Installed && s.InstanceState == manager.Running }
)

var actionRegistry = map[action]actionDef{
	actStart:   {enabled: installedStopped},
	actStop:    {enabled: installedRunning},
	actRestart: {enabled: installedRunning},
	actReload:  {enabled: installedRunning},
}

var actionLabels = map[action]string{
	actStart:        "Start",
	actStop:         "Stop",
	actRestart:      "Restart",
	actReload:       "Reload",
	actInstall:      "Install",
	actUpgrade:      "Upgrade",
	actUninstall:    "Uninstall",
	actAutostartOn:  "Enable autostart",
	actAutostartOff: "Disable autostart",
	actApplyConfig:  "Apply config",
}

// The TUI palette. Lipgloss downgrades to plain text when the output is not a
// terminal or NO_COLOR is set; adaptive colors stay readable on both light and
// dark terminals.
var (
	colText    = lipgloss.AdaptiveColor{Light: "#1f2937", Dark: "#D8E2E8"}
	colRunning = lipgloss.AdaptiveColor{Light: "#15803d", Dark: "#40D99A"}
	colStopped = lipgloss.AdaptiveColor{Light: "#b45309", Dark: "#E9B75F"}
	colError   = lipgloss.AdaptiveColor{Light: "#b91c1c", Dark: "#EF7777"}
	colAccent  = lipgloss.AdaptiveColor{Light: "#1d4ed8", Dark: "#66A8FF"}
	colDim     = lipgloss.AdaptiveColor{Light: "#6b7280", Dark: "#78919E"}
)

var (
	styleText      = lipgloss.NewStyle().Foreground(colText)
	styleRunning   = lipgloss.NewStyle().Foreground(colRunning).Bold(true)
	styleStopped   = lipgloss.NewStyle().Foreground(colStopped).Bold(true)
	styleWarning   = lipgloss.NewStyle().Foreground(colStopped)
	styleUpgrading = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleSuccess   = lipgloss.NewStyle().Foreground(colRunning).Bold(true)
	styleError     = lipgloss.NewStyle().Foreground(colError)
	styleDanger    = lipgloss.NewStyle().Foreground(colError).Bold(true)
	styleAccent    = lipgloss.NewStyle().Foreground(colAccent)
	styleSelected  = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleDim       = lipgloss.NewStyle().Foreground(colDim)
	styleSection   = lipgloss.NewStyle().Foreground(colDim).Bold(true)
	styleTitle     = lipgloss.NewStyle().Foreground(colText).Bold(true)
	styleCard      = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colDim).
			Padding(0, 1)
	styleDialog = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colStopped).
			Padding(1, 2)
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const (
	spinnerInterval = 80 * time.Millisecond
	// Keep fast Reload operations visible without delaying the service call.
	reloadFeedbackMinDuration = 600 * time.Millisecond
)

type tickMsg struct{}

func tickCmd() tea.Cmd {
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

type model struct {
	ctx              context.Context
	control          manager.ServiceControl
	lifecycle        manager.LifecycleManager
	config           manager.ConfigManager
	schedule         manager.ScheduleManager
	status           *manager.Status
	statusErr        error
	configStatus     manager.ConfigApplyStatus
	configErr        error
	scheduleInterval time.Duration
	scheduleActive   bool
	scheduleErr      error
	scheduleAdvice   string
	ready            bool
	executing        action
	execResult       string
	resultLabel      string
	actionErr        error
	phaseLabel       string
	phaseMsg         string
	startedAt        time.Time
	spinnerFrame     int

	width  int
	height int

	mode           viewMode
	keepBackup     bool
	versions       []manager.VersionInfo
	versionsErr    error
	selectedIdx    int
	actionKey      string
	configTab      configTab
	previewContent string
	previewOffset  int
	previewErr     error
	previewLoading bool
	readOffset     int
}

type statusMsg struct {
	status           *manager.Status
	err              error
	configStatus     manager.ConfigApplyStatus
	configErr        error
	scheduleInterval time.Duration
	scheduleActive   bool
	scheduleErr      error
	scheduleAdvice   string
}

type actionDoneMsg struct {
	action action
	err    error
}

type progressMsg struct {
	phase   manager.InstallationPhase
	message string
	err     error
	nextCmd tea.Cmd
}

type versionsMsg struct {
	versions []manager.VersionInfo
	err      error
}

type configPreviewMsg struct {
	content string
	err     error
}

type subscriptionEditMsg struct {
	err error
}

type scheduleDoneMsg struct {
	interval time.Duration
	err      error
}

var schedulePresets = []time.Duration{0, time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

func editSubscriptionCmd(cfg manager.ConfigManager, ctx context.Context) tea.Cmd {
	file, err := os.CreateTemp("", "mihomo-subscription-*")
	if err != nil {
		return func() tea.Msg { return subscriptionEditMsg{err: err} }
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(path)
		return func() tea.Msg { return subscriptionEditMsg{err: err} }
	}

	command, err := editor.ConfiguredCommand(path)
	if err != nil {
		os.Remove(path)
		return func() tea.Msg { return subscriptionEditMsg{err: err} }
	}
	return tea.ExecProcess(command, func(runErr error) tea.Msg {
		defer os.Remove(path)
		if runErr != nil {
			return subscriptionEditMsg{err: fmt.Errorf("editor failed: %w", runErr)}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return subscriptionEditMsg{err: err}
		}
		if strings.TrimSpace(string(data)) == "" {
			return subscriptionEditMsg{err: fmt.Errorf("subscription source cannot be empty")}
		}
		if err := cfg.SetSubscriptionSource(ctx, string(data)); err != nil {
			return subscriptionEditMsg{err: err}
		}
		return subscriptionEditMsg{}
	})
}

// applyConfigCmd applies already fetched subscription data. Fetching is a
// separate action, so this never touches the network.
func applyConfigCmd(cfg manager.ConfigManager, ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		return actionDoneMsg{action: actApplyConfig, err: cfg.ApplyConfig(ctx)}
	}
}

func tuiContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (m model) Init() tea.Cmd {
	return fetchStatusCmd(m.control, m.config, m.schedule, tuiContext(m.ctx))
}

func fetchStatusCmd(ctrl manager.ServiceControl, cfg manager.ConfigManager, schedule manager.ScheduleManager, ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		s, err := ctrl.Status(ctx)
		configStatus, configErr := cfg.LastConfigApply(ctx)
		var interval time.Duration
		var active bool
		var scheduleErr error
		var scheduleAdvice string
		if schedule != nil {
			interval, active, scheduleErr = schedule.ScheduleStatus(ctx)
			if advice, adviceErr := schedule.ScheduleAdvice(ctx); adviceErr == nil {
				scheduleAdvice = advice
			}
		}
		return statusMsg{status: s, err: err, configStatus: configStatus, configErr: configErr, scheduleInterval: interval, scheduleActive: active, scheduleErr: scheduleErr, scheduleAdvice: scheduleAdvice}
	}
}

func fetchConfigPreview(cfg manager.ConfigManager, ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		s, err := cfg.PreviewConfig(ctx)
		return configPreviewMsg{content: s, err: err}
	}
}

func fetchVersionsCmd(lifecycle manager.LifecycleManager, ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		v, err := lifecycle.ListVersions(ctx)
		return versionsMsg{versions: v, err: err}
	}
}

func execActionCmd(ctrl manager.ServiceControl, lifecycle manager.LifecycleManager, a action, progressCh chan<- progressMsg, version string, keepBackup bool) tea.Cmd {
	return execActionCmdWithContext(context.Background(), ctrl, lifecycle, a, progressCh, version, keepBackup)
}

func execActionCmdWithContext(ctx context.Context, ctrl manager.ServiceControl, lifecycle manager.LifecycleManager, a action, progressCh chan<- progressMsg, version string, keepBackup bool) tea.Cmd {
	return func() tea.Msg {
		var err error
		switch a {
		case actStart:
			err = ctrl.Start(ctx)
		case actStop:
			err = ctrl.Stop(ctx)
		case actRestart:
			err = ctrl.Restart(ctx)
		case actReload:
			err = ctrl.Reload(ctx)
		case actInstall:
			err = lifecycle.Install(ctx, version, true, func(e manager.ProgressEvent) {
				if progressCh != nil {
					progressCh <- progressMsg{phase: e.Phase, message: e.Message, err: e.Error}
				}
			})
		case actUpgrade:
			err = lifecycle.Upgrade(ctx, version, func(e manager.ProgressEvent) {
				if progressCh != nil {
					progressCh <- progressMsg{phase: e.Phase, message: e.Message, err: e.Error}
				}
			})
		case actUninstall:
			err = lifecycle.Uninstall(ctx, keepBackup, func(e manager.ProgressEvent) {
				if progressCh != nil {
					progressCh <- progressMsg{phase: e.Phase, message: e.Message, err: e.Error}
				}
			})
		case actAutostartOn:
			err = ctrl.SetAutoStart(ctx, true)
		case actAutostartOff:
			err = ctrl.SetAutoStart(ctx, false)
		}
		if progressCh != nil {
			close(progressCh)
		}
		return actionDoneMsg{action: a, err: err}
	}
}
