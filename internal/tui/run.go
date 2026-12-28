package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

// ---------------------------------------------------------------------------
// Reading offsets
// ---------------------------------------------------------------------------

// windowLines returns the visible slice of lines and the offset clamped to a
// valid window position.
func windowLines(lines []string, offset, height int) ([]string, int) {
	if height <= 0 || len(lines) == 0 {
		return nil, 0
	}
	max := len(lines) - height
	if max < 0 {
		max = 0
	}
	if offset > max {
		offset = max
	}
	if offset < 0 {
		offset = 0
	}
	end := offset + height
	if end > len(lines) {
		end = len(lines)
	}
	return lines[offset:end], offset
}

func (m *model) resetViewOffsets() {
	m.readOffset = 0
	m.previewOffset = 0
}

// currentFrame reports the body window the current page renders with.
func (m model) currentFrame() frameInfo {
	_, info := m.renderPage(m.currentPage())
	return info
}

// clampViewOffset keeps the stored reading offset inside the current window,
// which is what a terminal resize changes. The offset used by the last frame is
// authoritative, so the stored value always matches what is on screen.
func (m *model) clampViewOffset() {
	info := m.currentFrame()
	if !info.valid || info.list {
		return
	}
	if info.preview {
		m.previewOffset = info.offset
		return
	}
	m.readOffset = info.offset
}

// scrollBody moves the reading offset of the page body by one line or one page.
// The preview body (and only the preview body) scrolls with previewOffset, so an
// error page shown inside the Preview tab still scrolls normally.
func (m *model) scrollBody(key string) {
	info := m.currentFrame()
	if !info.valid || info.total <= info.bodyHeight {
		return
	}
	step := 0
	switch key {
	case "up", "k":
		step = -1
	case "down", "j":
		step = 1
	case "pgup":
		step = -max(1, info.bodyHeight)
	case "pgdown":
		step = max(1, info.bodyHeight)
	default:
		return
	}
	if info.preview {
		m.previewOffset += step
	} else {
		m.readOffset += step
	}
	m.clampViewOffset()
}

// updateResizeOnly handles keys while the terminal is below the minimum size:
// business actions are refused and only the page's exit shortcut works.
func (m model) updateResizeOnly(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.mode {
	case modeStatus:
		if msg.String() == "q" || msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	case modeConfirmUninstall:
		if key := msg.String(); key == "n" || key == "N" || key == "q" {
			m.mode = modeStatus
			m.resetViewOffsets()
		}
	default:
		if key := msg.String(); key == "q" || key == "esc" {
			m.mode = modeStatus
			m.resetViewOffsets()
		}
	}
	return m, nil
}

func Run(ctx context.Context, ctrl manager.ServiceControl, lifecycle manager.LifecycleManager, cfg manager.ConfigManager, schedule manager.ScheduleManager) error {
	p := tea.NewProgram(model{ctx: ctx, control: ctrl, lifecycle: lifecycle, config: cfg, schedule: schedule}, tea.WithContext(ctx), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
