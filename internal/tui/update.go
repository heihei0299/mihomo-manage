package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		previousWidth := m.viewWidth()
		m.width = msg.Width
		m.height = msg.Height
		if previousWidth != m.viewWidth() && m.previewOffset > 0 && m.currentPage().preview {
			// Re-wrap the preview around the source line that was at the top.
			m.previewOffset = m.previewOffsetForWidth(previousWidth)
		}
		m.clampViewOffset()
		return m, nil

	case tickMsg:
		if m.executing == actNone {
			return m, nil
		}
		m.spinnerFrame++
		return m, tickCmd()

	case tea.KeyMsg:
		if m.executing != actNone {
			return m, nil
		}
		if m.layoutMode() == layoutTooSmall {
			return m.updateResizeOnly(msg)
		}

		switch m.mode {
		case modeConfirmUninstall:
			return m.updateConfirmUninstall(msg)
		case modeChooseVersion:
			return m.updateChooseVersion(msg)
		case modeConfig:
			return m.updateConfigMode(msg)
		case modeSchedule:
			return m.updateScheduleMode(msg)
		case modeHelp:
			return m.updateHelpMode(msg)
		}

		if next, cmd, ok := m.dispatchMenuKey(msg.String()); ok {
			return next, cmd
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "r":
			return m, fetchStatusCmd(m.control, m.config, m.schedule, tuiContext(m.ctx))
		case "?":
			m.mode = modeHelp
			m.resetViewOffsets()
			return m, nil
		case "enter":
			if items := m.statusMenuItems(); len(items) > 0 {
				idx := m.menuFocusIndex(items)
				next, cmd, _ := m.dispatchMenuKey(items[idx].key)
				return next, cmd
			}
		case "tab":
			m.moveMenuFocus(1)
		case "shift+tab":
			m.moveMenuFocus(-1)
		case "left", "h":
			m.moveMenuColumn(-1)
		case "right", "l":
			m.moveMenuColumn(1)
		case "up", "k":
			if info := m.currentFrame(); info.valid && info.total > info.bodyHeight {
				m.scrollBody(msg.String())
			} else {
				m.moveMenuFocus(-1)
			}
		case "down", "j":
			if info := m.currentFrame(); info.valid && info.total > info.bodyHeight {
				m.scrollBody(msg.String())
			} else {
				m.moveMenuFocus(1)
			}
		case "pgup", "pgdown":
			m.scrollBody(msg.String())
		}
		return m, nil

	case statusMsg:
		m.ready = true
		m.status = msg.status
		m.statusErr = msg.err
		m.configStatus = msg.configStatus
		m.configErr = msg.configErr
		m.scheduleInterval = msg.scheduleInterval
		m.scheduleActive = msg.scheduleActive
		m.scheduleErr = msg.scheduleErr
		m.scheduleAdvice = msg.scheduleAdvice
		if items := m.statusMenuItems(); len(items) > 0 {
			m.actionKey = items[m.menuFocusIndex(items)].key
		} else {
			m.actionKey = ""
		}
		// Refreshed status replaces the page content; reading starts over.
		m.readOffset = 0
		return m, nil

	case versionsMsg:
		m.versionsErr = msg.err
		if msg.err == nil {
			m.versions = msg.versions
		} else {
			m.versions = nil
		}
		return m, nil

	case configPreviewMsg:
		m.previewLoading = false
		m.previewErr = msg.err
		if msg.err == nil {
			m.previewContent = msg.content
			m.previewOffset = 0
		}
		return m, nil

	case scheduleDoneMsg:
		m.mode = modeStatus
		m.recordResult("Schedule update", msg.err)
		m.resetViewOffsets()
		return m, fetchStatusCmd(m.control, m.config, m.schedule, tuiContext(m.ctx))

	case subscriptionEditMsg:
		m.recordResult("Subscription source update", msg.err)
		m.previewLoading = true
		m.previewErr = nil
		return m, fetchConfigPreview(m.config, tuiContext(m.ctx))

	case progressMsg:
		m.phaseLabel = msg.phase.String()
		m.phaseMsg = msg.message
		return m, msg.nextCmd

	case actionDoneMsg:
		if msg.action == actReload && m.executing == actReload {
			if remaining := reloadFeedbackMinDuration - time.Since(m.startedAt); remaining > 0 {
				return m, tea.Tick(remaining, func(time.Time) tea.Msg { return msg })
			}
		}
		m.executing = actNone
		m.mode = modeStatus
		m.recordResult(actionLabels[msg.action], msg.err)
		m.resetViewOffsets()
		return m, fetchStatusCmd(m.control, m.config, m.schedule, tuiContext(m.ctx))
	}
	return m, nil
}

func (m model) dispatchMenuKey(key string) (tea.Model, tea.Cmd, bool) {
	for _, item := range m.statusMenuItems() {
		if item.key == key {
			m.actionKey = key
			break
		}
	}
	switch key {
	case "c":
		if isInstalled(m.status) {
			m.mode = modeConfig
			m.configTab = configTabSubscription
			m.previewErr = nil
			m.resetViewOffsets()
			m.previewLoading = true
			return m, fetchConfigPreview(m.config, tuiContext(m.ctx)), true
		}
	case "1":
		if isActionAllowed(m.status, actStart) {
			next, cmd := m.startAction(actStart, "latest")
			return next, cmd, true
		}
	case "2":
		if isActionAllowed(m.status, actStop) {
			next, cmd := m.startAction(actStop, "")
			return next, cmd, true
		}
	case "3":
		if isActionAllowed(m.status, actRestart) {
			next, cmd := m.startAction(actRestart, "")
			return next, cmd, true
		}
	case "4":
		if isActionAllowed(m.status, actReload) {
			next, cmd := m.startAction(actReload, "")
			return next, cmd, true
		}
	case "5":
		if m.status != nil && m.status.Installed {
			m.mode = modeChooseVersion
			m.versions = nil
			m.versionsErr = nil
			m.selectedIdx = 0
			m.resetViewOffsets()
			return m, fetchVersionsCmd(m.lifecycle, tuiContext(m.ctx)), true
		}
	case "i":
		if !isInstalled(m.status) {
			next, cmd := m.startAction(actInstall, "latest")
			return next, cmd, true
		}
	case "a":
		if isInstalled(m.status) {
			if m.status.AutoStartEnabled {
				next, cmd := m.startAction(actAutostartOff, "")
				return next, cmd, true
			}
			next, cmd := m.startAction(actAutostartOn, "")
			return next, cmd, true
		}
	case "t":
		if isInstalled(m.status) {
			m.mode = modeSchedule
			m.selectedIdx = schedulePresetIndex(m.scheduleInterval, m.scheduleActive)
			m.resetViewOffsets()
			return m, nil, true
		}
	case "u":
		if isInstalled(m.status) {
			m.mode = modeConfirmUninstall
			m.keepBackup = false
			m.resetViewOffsets()
			return m, nil, true
		}
	}
	return m, nil, false
}

// Menu keys keep focus stable when service state changes the available actions.
// Installed instances initially focus Config rather than service control.
func (m model) menuFocusIndex(items []menuItem) int {
	for i, item := range items {
		if item.key == m.actionKey {
			return i
		}
	}
	for i, item := range items {
		if item.key == "c" {
			return i
		}
	}
	return 0
}

func (m *model) moveMenuFocus(delta int) {
	items := m.statusMenuItems()
	if len(items) == 0 {
		m.actionKey = ""
		return
	}
	idx := (m.menuFocusIndex(items) + delta + len(items)) % len(items)
	m.actionKey = items[idx].key
}

func (m *model) moveMenuColumn(dir int) {
	items := m.statusMenuItems()
	if len(items) == 0 {
		return
	}
	split := 0
	for i, item := range items {
		if item.section != sectionService {
			split = i
			break
		}
	}
	if split == 0 {
		return
	}
	idx := m.menuFocusIndex(items)
	if dir > 0 && idx < split {
		idx = clampInt(split+idx, split, len(items)-1)
	} else if dir < 0 && idx >= split {
		idx = clampInt(idx-split, 0, split-1)
	}
	m.actionKey = items[idx].key
}

func (m model) updateHelpMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc", "?":
		m.mode = modeStatus
		m.resetViewOffsets()
		return m, nil
	case "up", "k", "down", "j", "pgup", "pgdown":
		m.scrollBody(msg.String())
	}
	return m, nil
}

func (m model) updateConfirmUninstall(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		return m.startAction(actUninstall, "")
	case "n", "N", "q":
		m.mode = modeStatus
		m.resetViewOffsets()
		return m, nil
	case "b", "B":
		m.keepBackup = !m.keepBackup
		return m, nil
	}
	return m, nil
}

func (m model) updateChooseVersion(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.versionsErr != nil {
		// The version list is replaced by a scrollable error report.
		switch msg.String() {
		case "up", "k", "down", "j", "pgup", "pgdown":
			m.scrollBody(msg.String())
			return m, nil
		}
	}
	switch msg.String() {
	case "down", "j":
		if m.selectedIdx < len(m.versions)-1 {
			m.selectedIdx++
		}
		return m, nil
	case "up", "k":
		if m.selectedIdx > 0 {
			m.selectedIdx--
		}
		return m, nil
	case "enter":
		if len(m.versions) > 0 {
			ver := m.versions[m.selectedIdx]
			return m.startAction(actUpgrade, ver.Tag)
		}
		return m, nil
	case "q", "esc":
		m.mode = modeStatus
		m.resetViewOffsets()
		return m, nil
	}
	return m, nil
}

func schedulePresetIndex(interval time.Duration, active bool) int {
	if !active {
		return 0
	}
	for i, preset := range schedulePresets {
		if preset == interval {
			return i
		}
	}
	return 0
}

func scheduleCommand(sched manager.ScheduleManager, ctx context.Context, interval time.Duration) tea.Cmd {
	return func() tea.Msg {
		var err error
		if interval == 0 {
			err = sched.StopSchedule(ctx)
		} else {
			err = sched.SetSchedule(ctx, interval)
		}
		return scheduleDoneMsg{interval: interval, err: err}
	}
}

func (m model) updateScheduleMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.mode = modeStatus
		m.resetViewOffsets()
		return m, nil
	case "up", "k":
		if m.selectedIdx > 0 {
			m.selectedIdx--
		}
	case "down", "j":
		if m.selectedIdx < len(schedulePresets)-1 {
			m.selectedIdx++
		}
	case "enter":
		m.clearResult()
		return m, scheduleCommand(m.schedule, tuiContext(m.ctx), schedulePresets[m.selectedIdx])
	}
	return m, nil
}

func (m model) updateConfigMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.mode = modeStatus
		m.resetViewOffsets()
		return m, nil
	case "tab", "right":
		m.configTab = (m.configTab + 1) % 3
		m.resetViewOffsets()
		return m, nil
	case "left":
		m.configTab = (m.configTab - 1 + 3) % 3
		m.resetViewOffsets()
		return m, nil
	case "r":
		m.previewLoading = true
		m.previewErr = nil
		return m, fetchConfigPreview(m.config, tuiContext(m.ctx))
	case "e":
		if m.configTab == configTabSubscription {
			m.clearResult()
			return m, editSubscriptionCmd(m.config, tuiContext(m.ctx))
		}
	case "a":
		return m.startConfigApply()
	case "up", "k", "down", "j", "pgup", "pgdown":
		m.scrollBody(msg.String())
	}
	return m, nil
}

func (m model) startConfigApply() (tea.Model, tea.Cmd) {
	m.clearResult()
	m.executing = actApplyConfig
	m.mode = modeStatus
	m.startedAt = time.Now()
	m.spinnerFrame = 0
	m.phaseLabel = ""
	m.phaseMsg = ""
	return m, tea.Batch(tickCmd(), applyConfigCmd(m.config, tuiContext(m.ctx)))
}

func (m model) startAction(a action, version string) (tea.Model, tea.Cmd) {
	m.clearResult()
	m.executing = a
	m.mode = modeStatus
	m.startedAt = time.Now()
	m.spinnerFrame = 0
	m.phaseLabel = ""
	m.phaseMsg = ""
	ch := make(chan progressMsg, 20)
	return m, tea.Batch(
		tickCmd(),
		progressReaderCmd(ch),
		execActionCmdWithContext(tuiContext(m.ctx), m.control, m.lifecycle, a, ch, version, m.keepBackup),
	)
}

func (m *model) clearResult() {
	m.execResult = ""
	m.resultLabel = ""
	m.actionErr = nil
}

func (m *model) recordResult(label string, err error) {
	m.resultLabel = label
	m.actionErr = err
	m.execResult = "success"
	if err != nil {
		m.execResult = "failed"
	}
}

func progressReaderCmd(ch <-chan progressMsg) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-ch
		if !ok {
			return nil
		}
		e.nextCmd = progressReaderCmd(ch)
		return e
	}
}

func isInstalled(s *manager.Status) bool {
	return s != nil && s.Installed
}

func isActionAllowed(s *manager.Status, a action) bool {
	if s == nil {
		return false
	}
	if !s.Installed {
		return a == actInstall
	}
	if def, ok := actionRegistry[a]; ok {
		return def.enabled(s)
	}
	return false
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	var b strings.Builder
	if h := d / time.Hour; h > 0 {
		fmt.Fprintf(&b, "%dh", h)
	}
	if m := (d % time.Hour) / time.Minute; m > 0 {
		fmt.Fprintf(&b, "%dm", m)
	}
	if s := (d % time.Minute) / time.Second; s > 0 {
		fmt.Fprintf(&b, "%ds", s)
	}
	return b.String()
}

func scheduleSummary(err error, active bool, interval time.Duration) string {
	if err != nil {
		var legacy manager.LegacyScheduleError
		if errors.As(err, &legacy) {
			return "legacy"
		}
		return "unknown"
	}
	if active {
		return "every " + formatDuration(interval)
	}
	return "off"
}
