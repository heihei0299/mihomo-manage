package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/heihei0299/mihomo-manage/internal/manager"
)

// ---------------------------------------------------------------------------
// Pages
// ---------------------------------------------------------------------------

// currentPage selects the page for the current model state.
func (m model) currentPage() page {
	switch {
	case !m.ready:
		return page{
			title:  titleStatus,
			body:   []string{styleDim.Render("Checking mihomo status...")},
			tokens: []string{styleDim.Render("q) Quit")},
			exit:   []string{styleDim.Render("q) Quit")},
		}
	case m.statusErr != nil:
		summary := m.resultSummary()
		if summary == "" {
			summary = styleError.Render("✗ Error: " + firstLine(m.statusErr.Error()))
		}
		body := styleBlock("Error: "+m.statusErr.Error(), m.viewWidth(), styleError)
		body = append(body, m.statusDetails(m.viewWidth())...)
		return page{
			title:      titleStatus,
			summary:    summary,
			body:       body,
			scrollable: true,
			offset:     m.readOffset,
			tokens:     []string{renderActionToken("r", "Retry", true), styleDim.Render("q) Quit")},
			exit:       []string{styleDim.Render("q) Quit")},
		}
	case m.executing != actNone:
		return m.executingPage()
	}
	switch m.mode {
	case modeConfirmUninstall:
		return m.uninstallPage()
	case modeChooseVersion:
		return m.versionChoicePage()
	case modeConfig:
		return m.configPage()
	case modeSchedule:
		return m.schedulePage()
	case modeHelp:
		return m.helpPage()
	}
	return m.statusPage()
}

func (m model) View() string {
	view, _ := m.renderPage(m.currentPage())
	return view
}

func (m model) statusView() string {
	view, _ := m.renderPage(m.statusPage())
	return view
}

func (m model) configView() string {
	view, _ := m.renderPage(m.configPage())
	return view
}

func (m model) versionChoiceView() string {
	view, _ := m.renderPage(m.versionChoicePage())
	return view
}

func (m model) scheduleView() string {
	view, _ := m.renderPage(m.schedulePage())
	return view
}

func (m model) uninstallView() string {
	view, _ := m.renderPage(m.uninstallPage())
	return view
}

func (m model) executingView() string {
	view, _ := m.renderPage(m.executingPage())
	return view
}

func (m model) executingPage() page {
	title := titleStatus
	label := "working..."
	switch m.executing {
	case actStart:
		label = "starting..."
	case actStop:
		label = "stopping..."
	case actRestart:
		label = "restarting..."
	case actReload:
		title = titleReload
		label = "Reloading mihomo configuration..."
	case actInstall:
		label = "installing..."
	case actUpgrade:
		label = "upgrading..."
	case actUninstall:
		label = "uninstalling..."
	case actAutostartOn:
		label = "enabling autostart..."
	case actAutostartOff:
		label = "disabling autostart..."
	}
	width := m.viewWidth()
	frame := spinnerFrames[m.spinnerFrame%len(spinnerFrames)]
	body := []string{styleAccent.Render(label + " " + frame)}
	if m.phaseMsg != "" {
		body = append(body, styleBlock(fmt.Sprintf("[%s] %s", m.phaseLabel, m.phaseMsg), width, styleDim)...)
	}
	tail := []string{}
	if !m.startedAt.IsZero() {
		tail = append(tail, styleDim.Render("elapsed "+time.Since(m.startedAt).Round(time.Second).String()))
	}
	return page{title: title, body: body, tail: tail}
}

func (m model) uninstallPage() page {
	backup := "no"
	backupStyle := styleDim
	if m.keepBackup {
		backup = "yes"
		backupStyle = styleRunning
	}
	inner := panelWidth(m.viewWidth()) - 4
	if inner < 1 {
		inner = 1
	}
	body := styleLines(wrapText("Uninstall mihomo?", inner), styleDanger)
	body = append(body, "")
	body = append(body, styleLines(wrapText("backup: "+backup+"  (b to toggle)", inner), backupStyle)...)
	dialog := strings.Split(styleDialog.Render(strings.Join(body, "\n")), "\n")
	return page{
		title:  titleUninstall,
		body:   dialog,
		tokens: []string{styleDanger.Render("y) Confirm"), renderActionToken("b", "Toggle backup", true), styleDim.Render("n) Cancel")},
		exit:   []string{styleDim.Render("n) Cancel")},
	}
}

func (m model) versionChoicePage() page {
	width := m.viewWidth()
	p := page{
		title:      titleVersions,
		scrollable: true,
		offset:     m.readOffset,
		tokens:     []string{styleDim.Render("↑↓) select"), styleAccent.Render("Enter) confirm"), styleDim.Render("q) cancel")},
		exit:       []string{styleDim.Render("q) cancel")},
	}
	prefix := []string{}
	if m.status != nil && m.status.Version != "" {
		prefix = []string{styleDim.Render(truncateLine("installed: "+m.status.Version, width))}
	}
	switch {
	case m.versionsErr != nil:
		p.body = append(prefix, "")
		p.body = append(p.body, styleBlock("Error loading versions: "+m.versionsErr.Error(), width, styleError)...)
		p.summary = styleError.Render("✗ Version list unavailable")
	case len(m.versions) == 0:
		p.body = append(prefix, styleDim.Render("No releases available."))
	default:
		// The list itself is navigated by the selection keys, so it must not
		// advertise the body scrolling shortcuts.
		p.scrollable = false
		p.list = &listSection{prefix: prefix, items: m.versionItems(), selected: m.selectedIdx}
	}
	return p
}

func (m model) versionItems() [][]string {
	width := m.viewWidth() - 2
	if width < 1 {
		width = 1
	}
	installed := ""
	if m.status != nil {
		installed = m.status.Version
	}
	items := make([][]string, 0, len(m.versions))
	for i, version := range m.versions {
		label := version.Tag
		isCurrent := installed != "" && version.Tag == installed
		if isCurrent && displayWidth(label+" (current)") <= width {
			label += " (current)"
		}
		lines := make([]string, 0, 2)
		for j, part := range wrapText(label, width) {
			prefix := "  "
			selected := i == m.selectedIdx
			if selected && j == 0 {
				prefix = "> "
			}
			switch {
			case selected:
				lines = append(lines, styleSelected.Render(prefix+part))
			case isCurrent:
				lines = append(lines, styleRunning.Render(prefix+part))
			default:
				lines = append(lines, styleText.Render(prefix+part))
			}
		}
		items = append(items, lines)
	}
	return items
}

// textCell is one labelled status value and the style applied to it.
type textCell struct {
	text  string
	style lipgloss.Style
}

type menuSection string

const (
	sectionService     menuSection = "SERVICE CONTROL"
	sectionConfig      menuSection = "CONFIGURATION"
	sectionMaintenance menuSection = "MAINTENANCE"
)

type menuItem struct {
	section menuSection
	key     string
	label   string
	danger  bool
}

func (m model) statusPage() page {
	p := page{
		title:      titleStatus,
		summary:    m.statusSummary(),
		scrollable: true,
		offset:     m.readOffset,
		exit:       []string{styleDim.Render("q) Quit")},
	}
	if m.status == nil {
		p.body = []string{styleDim.Render("No status available.")}
		p.tokens = []string{renderActionToken("r", "Refresh", true), styleDim.Render("q) Quit")}
		return p
	}
	p.body = m.statusCard()
	p.body = append(p.body, "")
	p.body = append(p.body, m.statusMenuLines()...)
	p.body = append(p.body, m.statusDetails(m.viewWidth())...)
	p.tokens = statusTokens()
	return p
}

// statusDetails keeps the complete error text in the scrollable body so it can
// be read instead of being dropped by the hint area.
func (m model) statusDetails(width int) []string {
	details := []string{}
	if m.configStatus.ErrorSummary != "" {
		details = append(details, "")
		details = append(details, styleBlock("Config error: "+m.configStatus.ErrorSummary, width, styleError)...)
	}
	if m.configStatus.SubscriptionStale {
		details = append(details, "")
		details = append(details, styleBlock("Subscription is newer than the applied config. Press c, then a, to apply it.", width, styleWarning)...)
	}
	if m.scheduleAdvice != "" {
		details = append(details, "")
		details = append(details, styleBlock("Schedule warning: "+m.scheduleAdvice, width, styleWarning)...)
	}
	if m.execResult == "failed" && m.actionErr != nil {
		details = append(details, "")
		details = append(details, styleBlock("✗ "+m.actionErr.Error(), width, styleError)...)
	}
	return details
}

// statusSummary is the single line shown in the fixed hint area.
func (m model) statusSummary() string {
	if summary := m.resultSummary(); summary != "" {
		return summary
	}
	if m.configStatus.ErrorSummary != "" {
		return styleError.Render("✗ Config error: " + firstLine(m.configStatus.ErrorSummary))
	}
	return ""
}

func (m model) resultSummary() string {
	switch m.execResult {
	case "success":
		return styleSuccess.Render("✓ " + m.resultLabel + " succeeded")
	case "failed":
		summary := "✗ " + m.resultLabel + " failed"
		if m.actionErr != nil {
			summary += ": " + firstLine(m.actionErr.Error())
		}
		return styleError.Render(summary)
	}
	return ""
}

func (m model) statusCells() []textCell {
	s := m.status
	state := s.InstanceState.String()
	glyph := "●"
	stateStyle := styleStopped
	switch {
	case !s.Installed:
		state, glyph, stateStyle = "not installed", "○", styleDim
	case s.InstanceState == manager.Running:
		stateStyle = styleRunning
	case s.InstanceState == manager.Upgrading:
		glyph, stateStyle = "◐", styleUpgrading
	}
	cells := []textCell{{text: glyph + " " + state, style: stateStyle}}
	if !s.Installed {
		return cells
	}

	version := s.Version
	versionStyle := styleText
	if version == "" {
		version = "unknown"
		versionStyle = styleWarning
	}
	autostart := "off"
	autostartStyle := styleDim
	if s.AutoStartEnabled {
		autostart = "on"
		autostartStyle = styleText
	}
	configState := string(m.configStatus.State)
	configStyle := styleText
	switch {
	case configState == "" || m.configErr != nil || m.configStatus.State == manager.ConfigUnknown:
		configState = "unknown"
		configStyle = styleWarning
	case m.configStatus.State == manager.ConfigApplyFailed ||
		m.configStatus.State == manager.ConfigValidationFailed ||
		m.configStatus.ErrorSummary != "":
		configStyle = styleError
	}
	scheduleText := scheduleSummary(m.scheduleErr, m.scheduleActive, m.scheduleInterval)
	scheduleStyle := styleDim
	switch {
	case scheduleText == "legacy" || scheduleText == "unknown":
		scheduleStyle = styleWarning
	case m.scheduleActive:
		scheduleStyle = styleText
	}
	return append(cells,
		textCell{text: "Core: " + version, style: versionStyle},
		textCell{text: "Autostart: " + autostart, style: autostartStyle},
		textCell{text: "Config: " + configState, style: configStyle},
		textCell{text: "Schedule: " + scheduleText, style: scheduleStyle},
	)
}

// statusCard uses two compact rows for ordinary values. Long values still wrap
// without truncation, and extra rows remain part of the scrollable body.
func (m model) statusCard() []string {
	cells := m.statusCells()
	width := m.viewWidth()
	if len(cells) == 1 {
		return renderColumn(cells, width)
	}
	lines := renderInlineCells(cells[:2], width)
	return append(lines, renderInlineCells([]textCell{cells[3], cells[2], cells[4]}, width)...)
}

func (m model) renderSectionCells(header string, cells []textCell) []string {
	width := m.viewWidth()
	if m.layoutMode() == layoutStandard {
		if lines, ok := renderCard(header, cells, width); ok {
			return lines
		}
	}
	return renderColumn(cells, width)
}

func renderCell(cell textCell, width int) []string {
	if width < 1 {
		return nil
	}
	return styleLines(wrapText(cell.text, width), cell.style)
}

func renderColumn(cells []textCell, width int) []string {
	lines := make([]string, 0, len(cells))
	for _, cell := range cells {
		lines = append(lines, renderCell(cell, width)...)
	}
	return lines
}

// renderInlineCells packs short values together while preserving long values
// and closing styles on every wrapped screen line.
func renderInlineCells(cells []textCell, width int) []string {
	var lines []string
	current := ""
	for _, cell := range cells {
		for i, part := range renderCell(cell, width) {
			if current != "" && i == 0 && displayWidth(current)+3+displayWidth(part) <= width {
				current += styleDim.Render(" · ") + part
				continue
			}
			if current != "" {
				lines = append(lines, current)
			}
			current = part
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func renderCard(header string, cells []textCell, width int) ([]string, bool) {
	pw := panelWidth(width)
	inner := pw - 4
	if inner < 8 {
		return nil, false
	}
	lines := make([]string, 0, len(cells)+1)
	if header != "" {
		h := styleSection.Render(truncateLine(header, inner))
		h += strings.Repeat(" ", max(0, inner-displayWidth(h)))
		lines = append(lines, h)
	}
	for _, cell := range cells {
		for _, line := range renderCell(cell, inner) {
			if len(lines) == 0 {
				line += strings.Repeat(" ", max(0, inner-displayWidth(line)))
			}
			lines = append(lines, line)
		}
	}
	return strings.Split(styleCard.Render(strings.Join(lines, "\n")), "\n"), true
}

func renderActionToken(key, label string, enabled bool) string {
	token := key + ") " + label
	if !enabled {
		// Unavailable actions stay readable without relying on colour alone.
		return styleDim.Render(token + " (n/a)")
	}
	return styleAccent.Render(token)
}

func (m model) statusMenuItems() []menuItem {
	s := m.status
	if !isInstalled(s) {
		return []menuItem{
			{section: sectionService, key: "i", label: "Install"},
		}
	}
	items := make([]menuItem, 0, 8)
	if isActionAllowed(s, actStart) {
		items = append(items, menuItem{section: sectionService, key: "1", label: "Start"})
	}
	if isActionAllowed(s, actStop) {
		items = append(items, menuItem{section: sectionService, key: "2", label: "Stop", danger: true})
	}
	if isActionAllowed(s, actRestart) {
		items = append(items, menuItem{section: sectionService, key: "3", label: "Restart"})
	}
	if isActionAllowed(s, actReload) {
		items = append(items, menuItem{section: sectionService, key: "4", label: "Reload"})
	}
	items = append(items, menuItem{section: sectionService, key: "5", label: "Upgrade"})

	autostart := "Enable autostart"
	if s.AutoStartEnabled {
		autostart = "Disable autostart"
	}
	items = append(items,
		menuItem{section: sectionConfig, key: "c", label: "Config"},
		menuItem{section: sectionConfig, key: "a", label: autostart},
		menuItem{section: sectionMaintenance, key: "t", label: "Schedule"},
		menuItem{section: sectionMaintenance, key: "u", label: "Uninstall", danger: true},
	)
	return items
}

func renderMenuItem(item menuItem, focused bool) string {
	token := item.key + ") " + item.label
	if focused {
		if item.danger {
			return styleSelected.Render("▸ ") + styleError.Render(token)
		}
		return styleSelected.Render("▸ " + token)
	}
	if item.danger {
		return styleError.Render("  " + token)
	}
	return styleText.Render("  " + token)
}

func (m model) statusMenuLines() []string {
	items := m.statusMenuItems()
	if len(items) == 0 {
		return nil
	}
	focusedIdx := m.menuFocusIndex(items)
	if m.layoutMode() != layoutStandard || !isInstalled(m.status) {
		lines := make([]string, 0, len(items)+1)
		if m.layoutMode() == layoutStandard {
			lines = append(lines, "  "+styleSection.Render(string(sectionService)))
		}
		for i, item := range items {
			lines = append(lines, renderMenuItem(item, i == focusedIdx))
		}
		return lines
	}

	pw := panelWidth(m.viewWidth())
	inner := pw - 4
	const gap = 4
	leftColWidth := (inner-gap)/2 + 2

	leftLines := []string{"  " + styleSection.Render(string(sectionService))}
	rightLines := []string{}
	var currentRightSection menuSection
	for i, item := range items {
		rendered := renderMenuItem(item, i == focusedIdx)
		if item.section == sectionService {
			leftLines = append(leftLines, rendered)
			continue
		}
		if item.section != currentRightSection {
			currentRightSection = item.section
			rightLines = append(rightLines, "  "+styleSection.Render(string(item.section)))
		}
		rightLines = append(rightLines, rendered)
	}

	rowCount := max(len(leftLines), len(rightLines))
	rows := make([]string, 0, rowCount)
	for i := 0; i < rowCount; i++ {
		left := ""
		if i < len(leftLines) {
			left = leftLines[i]
		}
		row := left + strings.Repeat(" ", max(0, leftColWidth-displayWidth(left)))
		if i < len(rightLines) {
			row += strings.Repeat(" ", gap) + rightLines[i]
		}
		rows = append(rows, row)
	}
	return rows
}

func statusTokens() []string {
	return []string{
		styleDim.Render("↑↓/Tab) Focus"),
		styleAccent.Render("Enter) Run"),
		styleDim.Render("?) Help"),
		styleDim.Render("r) Refresh"),
		styleDim.Render("q) Quit"),
	}
}

func (m model) helpPage() page {
	cells := []textCell{
		{text: "↑/↓, j/k, Tab    Move focus between actions (or scroll long output)", style: styleText},
		{text: "←/→, h/l         Switch between Service Control and Config/Maintenance", style: styleText},
		{text: "Enter            Execute the highlighted action", style: styleAccent},
		{text: "1-5              Start, Stop, Restart, Reload, Upgrade", style: styleText},
		{text: "c, a, t, u       Configuration, Autostart, Schedule, Uninstall", style: styleText},
		{text: "r                Refresh dashboard status", style: styleText},
		{text: "? / q / Esc      Close help and return to dashboard", style: styleDim},
		{text: "", style: styleDim},
		{text: "config: unknown  No managed subscription/override applied yet (press c)", style: styleWarning},
		{text: "schedule: legacy Legacy schedule detected (press t to update)", style: styleWarning},
	}
	return page{
		title:      titleHelp,
		body:       m.renderSectionCells("KEYBOARD SHORTCUTS & STATUS GUIDE", cells),
		scrollable: true,
		offset:     m.readOffset,
		tokens:     []string{styleDim.Render("?/q/Esc) Back")},
		exit:       []string{styleDim.Render("q) Back")},
	}
}

func (m model) configStatusDiagnosticCell() textCell {
	state := string(m.configStatus.State)
	switch {
	case m.configErr != nil:
		return textCell{text: "Status: unknown (" + firstLine(m.configErr.Error()) + ")", style: styleWarning}
	case state == "" || m.configStatus.State == manager.ConfigUnknown:
		return textCell{text: "Status: unknown (no managed subscription or override applied yet)", style: styleWarning}
	case m.configStatus.State == manager.ConfigApplyFailed || m.configStatus.State == manager.ConfigValidationFailed:
		return textCell{text: "Status: " + state, style: styleError}
	default:
		return textCell{text: "Status: " + state, style: styleRunning}
	}
}

func (m model) configPage() page {
	p := page{
		title:      titleConfig,
		tabs:       m.configTabsLine(),
		scrollable: true,
		offset:     m.readOffset,
		exit:       []string{styleDim.Render("q) Back")},
	}
	p.summary = m.resultSummary()
	width := m.viewWidth()
	switch m.configTab {
	case configTabSubscription:
		p.body = m.renderSectionCells("SUBSCRIPTION SOURCE", []textCell{
			{text: "Subscription source: remote or local", style: styleTitle},
			m.configStatusDiagnosticCell(),
			{text: "e) Edit source with $EDITOR (URL or local subscription-data)", style: styleAccent},
			{text: "CLI: mihomo-manager subscription set <url-or-data>", style: styleDim},
		})
		p.tokens = []string{
			styleDim.Render("Tab/← →) switch tab"),
			renderActionToken("e", "Edit", true),
			renderActionToken("r", "Refresh preview", true),
			styleDim.Render("q) Back"),
		}
	case configTabOverride:
		p.body = m.renderSectionCells("OVERRIDE & ROUTING RULES", []textCell{
			{text: "Override file: " + manager.OverrideFilePath, style: styleTitle},
			{text: "Edit with: mihomo-manager config override edit", style: styleAccent},
			{text: "Rules are embedded in the override file's 'rules:' field.", style: styleDim},
		})
		p.tokens = []string{styleDim.Render("Tab/← →) switch tab"), styleDim.Render("q) Back")}
	case configTabPreview:
		p = m.previewPage(p)
	}
	// Applying stored subscription data is available on every tab.
	if n := len(p.tokens); n > 0 {
		p.tokens = append(p.tokens[:n-1], renderActionToken("a", "Apply", true), p.tokens[n-1])
	}
	if m.execResult == "failed" && m.actionErr != nil {
		p.body = append(p.body, "")
		p.body = append(p.body, styleBlock("✗ "+m.actionErr.Error(), width, styleError)...)
	}
	return p
}

func (m model) configTabsLine() string {
	tabs := []string{"Subscription", "Override", "Preview"}
	parts := make([]string, 0, len(tabs))
	for i, tab := range tabs {
		if configTab(i) == m.configTab {
			parts = append(parts, styleSelected.Render("● ["+tab+"]"))
			continue
		}
		parts = append(parts, styleDim.Render("○ "+tab))
	}
	return strings.Join(parts, styleDim.Render("  ·  "))
}

func (m model) previewPage(p page) page {
	width := m.viewWidth()
	switch {
	case m.previewErr != nil:
		p.body = styleBlock("✗ "+m.previewErr.Error(), width, styleError)
		p.summary = styleError.Render("✗ Preview error")
		p.tokens = []string{renderActionToken("r", "Retry", true), styleDim.Render("q) Back")}
		p.scrollable = true
		p.offset = m.readOffset
	case m.previewContent == "" && m.previewLoading:
		p.body = []string{styleDim.Render("Loading preview...")}
		p.tokens = []string{styleDim.Render("q) Back")}
	case m.previewContent == "":
		p.body = []string{styleDim.Render("(empty)")}
		p.tokens = []string{renderActionToken("r", "Refresh", true), styleDim.Render("q) Back")}
	default:
		p.body, p.origin = wrapPreview(m.previewContent, width)
		p.offset = m.previewOffset
		p.preview = true
		p.tokens = []string{renderActionToken("r", "Refresh", true), styleDim.Render("q) Back")}
	}
	return p
}

// wrapPreview lays the configuration out on screen lines and records which
// source line every screen line came from, so the footer can keep reporting
// source ranges while scrolling uses screen lines.
func wrapPreview(content string, width int) ([]string, []int) {
	source := strings.Split(content, "\n")
	screen := make([]string, 0, len(source))
	origin := make([]int, 0, len(source))
	for line, text := range source {
		for _, part := range wrapText(text, width) {
			screen = append(screen, part)
			origin = append(origin, line)
		}
	}
	return screen, origin
}

func (m model) previewScreenLines(width int) ([]string, []int) {
	return wrapPreview(m.previewContent, width)
}

// previewOffsetForWidth keeps the source line that was at the top of the
// preview in view when the terminal width changes and the content re-wraps.
func (m model) previewOffsetForWidth(previousWidth int) int {
	_, previousOrigin := m.previewScreenLines(previousWidth)
	if len(previousOrigin) == 0 {
		return 0
	}
	index := clampInt(m.previewOffset, 0, len(previousOrigin)-1)
	source := previousOrigin[index]
	_, origin := m.previewScreenLines(m.viewWidth())
	for i, line := range origin {
		if line >= source {
			return i
		}
	}
	return max(0, len(origin)-1)
}

func (m model) schedulePage() page {
	current := scheduleSummary(m.scheduleErr, m.scheduleActive, m.scheduleInterval)
	activeIdx := -1
	if m.scheduleErr == nil {
		activeIdx = schedulePresetIndex(m.scheduleInterval, m.scheduleActive)
	}
	items := make([][]string, 0, len(schedulePresets))
	for i, preset := range schedulePresets {
		label := formatDuration(preset)
		if i == activeIdx {
			label += " (current)"
		}
		switch {
		case i == m.selectedIdx:
			items = append(items, []string{styleSelected.Render("> " + label)})
		case i == activeIdx:
			items = append(items, []string{styleRunning.Render("  " + label)})
		default:
			items = append(items, []string{"  " + label})
		}
	}
	return page{
		title: titleSchedule,
		list: &listSection{
			prefix:   styleLines(wrapText("current: "+current, m.viewWidth()), styleDim),
			items:    items,
			selected: m.selectedIdx,
		},
		tokens: []string{styleDim.Render("↑↓) select"), styleAccent.Render("Enter) apply"), styleDim.Render("q) cancel")},
		exit:   []string{styleDim.Render("q) cancel")},
	}
}
