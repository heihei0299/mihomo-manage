package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// ---------------------------------------------------------------------------
// Layout
// ---------------------------------------------------------------------------

// Layout thresholds. The dashboard renders a standard layout on terminals of
// at least 80x24, a compact layout down to 60x16 and a resize hint below that.
const (
	standardLayoutWidth  = 80
	standardLayoutHeight = 24
	minimumLayoutWidth   = 60
	minimumLayoutHeight  = 16
	defaultLayoutWidth   = 80
	defaultLayoutHeight  = 24
	maxDashboardWidth    = 88
)

const (
	titleStatus    = "mihomo-manager · Status"
	titleReload    = "mihomo-manager · Reload"
	titleConfig    = "mihomo-manager · Configuration"
	titleVersions  = "mihomo-manager · Select version"
	titleSchedule  = "mihomo-manager · Schedule subscription update"
	titleUninstall = "mihomo-manager · Uninstall"
	titleHelp      = "mihomo-manager · Help"
)

func panelWidth(width int) int {
	if width > maxDashboardWidth {
		return maxDashboardWidth
	}
	return width
}

type layoutMode int

const (
	layoutStandard layoutMode = iota
	layoutCompact
	layoutTooSmall
)

// viewWidth is the rendering budget for the current terminal width. Until the
// first window size event arrives the conventional 80x24 budget is used, so
// the dashboard never flashes the resize hint on startup.
func (m model) viewWidth() int {
	if m.width > 0 {
		return m.width
	}
	return defaultLayoutWidth
}

func (m model) viewHeight() int {
	if m.height > 0 {
		return m.height
	}
	return defaultLayoutHeight
}

func (m model) layoutMode() layoutMode {
	w, h := m.viewWidth(), m.viewHeight()
	switch {
	case w >= standardLayoutWidth && h >= standardLayoutHeight:
		return layoutStandard
	case w >= minimumLayoutWidth && h >= minimumLayoutHeight:
		return layoutCompact
	default:
		return layoutTooSmall
	}
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func displayWidth(line string) int {
	return ansi.StringWidth(line)
}

// truncateLine shortens a rendered line to width cells and marks the cut with
// an ellipsis so clipped text stays recognisable.
func truncateLine(line string, width int) string {
	if width <= 0 {
		return ""
	}
	if displayWidth(line) <= width {
		return line
	}
	out := ansi.Truncate(line, width, "…")
	if strings.Contains(out, "\x1b[") && !strings.HasSuffix(out, "\x1b[0m") && !strings.HasSuffix(out, "\x1b[m") {
		out += "\x1b[0m"
	}
	return out
}

func renderTitle(title string, width int) string {
	plain := truncateLine(title, width)
	if prefix, suffix, ok := strings.Cut(plain, " · "); ok {
		return styleSelected.Render(prefix) + styleDim.Render(" · ") + styleTitle.Render(suffix)
	}
	return styleTitle.Render(plain)
}

func renderRule(width int) string {
	pw := panelWidth(width)
	if pw <= 0 {
		return ""
	}
	return styleDim.Render(strings.Repeat("─", pw))
}

// wrapText lays one logical line out over as many width-cell lines as needed.
// It is a hard wrap: every character survives, including leading indentation,
// runs of spaces and trailing spaces, so configuration text can be rebuilt from
// the screen lines. Tabs are expanded for display only and widths are measured
// in terminal cells (wide runes, combining marks and ANSI styles included). The
// source text itself is never modified.
func wrapText(line string, width int) []string {
	if width < 1 {
		width = 1
	}
	line = strings.ReplaceAll(line, "\t", "    ")
	if displayWidth(line) <= width {
		return []string{line}
	}
	parts := strings.Split(ansi.Hardwrap(line, width, true), "\n")
	if len(parts) == 0 {
		return []string{""}
	}
	return parts
}

// styleBlock wraps every logical line before styling it line by line, so each
// rendered screen line opens and closes its own escape sequences and clipping
// a line cannot lose a colour reset.
func styleBlock(text string, width int, style lipgloss.Style) []string {
	logical := strings.Split(text, "\n")
	lines := make([]string, 0, len(logical))
	for _, line := range logical {
		for _, part := range wrapText(line, width) {
			lines = append(lines, style.Render(part))
		}
	}
	return lines
}

// firstLine returns the first line of text, for the one-line hint area.
func firstLine(text string) string {
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		return text[:i]
	}
	return text
}

// layoutTokens arranges complete "key) action" tokens into as many lines as the
// width requires. Tokens are never split between lines.
func layoutTokens(tokens []string, width int) []string {
	if width <= 0 || len(tokens) == 0 {
		return nil
	}
	const gapWidth = 3
	gap := styleDim.Render(" · ")
	lines := make([]string, 0, 2)
	current := ""
	currentWidth := 0
	for _, token := range tokens {
		if token == "" {
			continue
		}
		token = truncateLine(token, width)
		tokenWidth := displayWidth(token)
		switch {
		case currentWidth == 0:
			current, currentWidth = token, tokenWidth
		case currentWidth+gapWidth+tokenWidth > width:
			lines = append(lines, current)
			current, currentWidth = token, tokenWidth
		default:
			current += gap + token
			currentWidth += gapWidth + tokenWidth
		}
	}
	if currentWidth > 0 {
		lines = append(lines, current)
	}
	return lines
}

// shrinkHelp keeps the shortcut block inside limit lines and always keeps the
// page's exit shortcut visible.
func shrinkHelp(lines []string, limit int, exit string, width int) []string {
	if limit < 1 {
		return nil
	}
	if len(lines) <= limit {
		return lines
	}
	kept := append([]string{}, lines[:limit-1]...)
	if exit == "" {
		return kept
	}
	return append(kept, truncateLine(exit, width))
}

// clipLines trims text to limit lines and marks the omitted remainder.
func clipLines(lines []string, limit, width int) []string {
	if limit <= 0 {
		return nil
	}
	if len(lines) <= limit {
		return lines
	}
	kept := append([]string{}, lines[:limit-1]...)
	return append(kept, truncateLine(lines[limit-1]+"…", width))
}

func styleLines(lines []string, style lipgloss.Style) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = style.Render(line)
	}
	return out
}

func joinLines(lines []string, width int) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = truncateLine(line, width)
	}
	return strings.Join(out, "\n")
}

// ---------------------------------------------------------------------------
// Page frame
// ---------------------------------------------------------------------------

// page describes one dashboard screen. The shared frame paints a title, an
// optional tab bar, a body, a feedback area and the shortcut lines; only the
// body absorbs whatever height is left over.
type page struct {
	title      string
	tabs       string
	summary    string
	body       []string
	tail       []string
	list       *listSection
	tokens     []string
	exit       []string
	scrollable bool
	offset     int
	origin     []int
	preview    bool
}

// listSection is a selectable list whose window follows the selection so the
// highlighted entry always stays visible.
type listSection struct {
	prefix   []string
	items    [][]string
	selected int
}

// frameInfo reports the body window that was rendered so the update path can
// clamp reading offsets against the same budget. preview marks a body that is
// the wrapped configuration, which is the only body scrolled by previewOffset.
type frameInfo struct {
	valid      bool
	bodyHeight int
	offset     int
	total      int
	preview    bool
	list       bool
}

// frameParts is the page content after the height budget has been applied.
type frameParts struct {
	header   []string
	body     []string
	divider  string
	tail     []string
	position string
	summary  []string
	help     []string
	offset   int
	total    int
	preview  bool
}

var scrollTokens = []string{styleDim.Render("↑↓/jk) scroll"), styleDim.Render("PgUp/PgDn) page")}

func firstToken(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	return tokens[0]
}

// renderPage lays a page out inside the current terminal size.
func (m model) renderPage(p page) (string, frameInfo) {
	width, height := m.viewWidth(), m.viewHeight()
	if m.layoutMode() == layoutTooSmall {
		return renderResizeHint(p, width, height), frameInfo{}
	}
	parts := m.layoutPage(p, width, height)
	lines := make([]string, 0, len(parts.header)+len(parts.body)+len(parts.tail)+len(parts.summary)+len(parts.help)+2)
	lines = append(lines, parts.header...)
	lines = append(lines, parts.body...)
	if len(parts.body) > 0 && len(parts.body) < parts.total && !p.scrollable && p.list == nil {
		// A clipped body on a non-scrollable page (the progress view) ends with
		// an ellipsis instead of silently disappearing.
		lines[len(lines)-1] = truncateLine(lines[len(lines)-1]+"…", width)
	}
	footerHeight := len(parts.tail) + len(parts.summary) + len(parts.help)
	if parts.divider != "" {
		footerHeight++
	}
	if parts.position != "" {
		footerHeight++
	}
	// Only the body absorbs spare rows; feedback and shortcuts stay anchored.
	for len(lines) < height-footerHeight {
		lines = append(lines, "")
	}
	bodyEnd := len(lines)
	if parts.divider != "" {
		lines = append(lines, parts.divider)
	}
	if parts.position != "" {
		lines = append(lines, parts.position)
	}
	lines = append(lines, parts.tail...)
	lines = append(lines, parts.summary...)
	lines = append(lines, parts.help...)
	if overflow := len(lines) - height; overflow > 0 {
		// Defensive: the height budget above should already fit, but never paint
		// outside the window. Body lines are dropped before status lines.
		body := lines[len(parts.header):bodyEnd]
		if overflow <= len(body) {
			body = body[:len(body)-overflow]
			tail := append([]string{}, lines[bodyEnd:]...)
			lines = append(append(lines[:len(parts.header)], body...), tail...)
		} else {
			lines = lines[len(lines)-height:]
		}
	}
	return joinLines(lines, width), frameInfo{
		valid:      true,
		bodyHeight: len(parts.body),
		offset:     parts.offset,
		total:      parts.total,
		preview:    parts.preview,
		list:       p.list != nil,
	}
}

// layoutPage resolves the height budget. The header, the pinned tail, the
// one-line summary and the source-range line are measured first and the body
// receives the remainder; the shortcut block is measured once more when a
// scrolling hint is needed. There is no retry loop, so the body window, the
// reading offset and the footer always come from the same budget.
func (m model) layoutPage(p page, width, height int) frameParts {
	parts := frameParts{preview: p.preview, total: contentTotal(p)}
	if p.title != "" {
		parts.header = append(parts.header, renderTitle(p.title, width))
	}
	if p.tabs != "" {
		parts.header = append(parts.header, truncateLine(p.tabs, width))
	}
	standard := m.layoutMode() == layoutStandard
	if standard && len(parts.header) > 0 {
		parts.header = append(parts.header, renderRule(width))
	}

	pinned := len(p.tail)
	summaryLines := 0
	if p.summary != "" {
		summaryLines = 1
	}
	positionLines := 0
	if p.preview {
		positionLines = 1
	}

	base := append([]string{}, p.tokens...)
	help := layoutTokens(base, width)
	dividerLines := 0
	if standard && (len(help) > 0 || summaryLines > 0 || positionLines > 0 || pinned > 0) {
		dividerLines = 1
	}
	budget := func(helpLines []string) int {
		return height - len(parts.header) - dividerLines - len(helpLines) - summaryLines - positionLines - pinned
	}
	bodyHeight := budget(help)
	if p.scrollable && parts.total > bodyHeight {
		help = layoutTokens(append(base, scrollTokens...), width)
		bodyHeight = budget(help)
	}
	if bodyHeight < 0 {
		// Extremely small frames keep the exit shortcut and drop the summary
		// and the source-range line rather than the body.
		dividerLines = 0
		limit := height - len(parts.header) - summaryLines - positionLines - pinned
		if limit < 1 {
			limit = 1
		}
		help = shrinkHelp(help, limit, firstToken(p.exit), width)
		bodyHeight = budget(help)
		if bodyHeight < 0 && summaryLines > 0 {
			summaryLines = 0
			bodyHeight = budget(help)
		}
		if bodyHeight < 0 && positionLines > 0 {
			positionLines = 0
			bodyHeight = budget(help)
		}
		if bodyHeight < 0 {
			bodyHeight = 0
		}
	}

	body, offset, total := m.bodyWindow(p, bodyHeight)
	parts.body = body
	parts.offset = offset
	parts.total = total
	parts.help = help
	parts.tail = append([]string{}, p.tail...)
	if dividerLines > 0 {
		parts.divider = renderRule(width)
	}
	if summaryLines > 0 {
		parts.summary = []string{truncateLine(p.summary, width)}
	}
	if positionLines > 0 && len(body) > 0 {
		parts.position = styleDim.Render(m.previewPosition(p.origin, offset, len(body)))
	}
	return parts
}

// contentTotal is the number of body lines before windowing.
func contentTotal(p page) int {
	if p.list != nil {
		total := len(p.list.prefix)
		for _, item := range p.list.items {
			total += len(item)
		}
		return total
	}
	return len(p.body)
}

// bodyWindow returns the body lines that fit in height cells.
func (m model) bodyWindow(p page, height int) ([]string, int, int) {
	if p.list != nil {
		return listWindow(p.list, height)
	}
	if height <= 0 {
		return nil, 0, len(p.body)
	}
	offset := p.offset
	if !p.scrollable {
		offset = 0
	}
	lines, offset := windowLines(p.body, offset, height)
	return lines, offset, len(p.body)
}

// listWindow windows a selectable list so the selected entry stays visible. At
// least one list row always wins over the installed summary.
func listWindow(l *listSection, height int) ([]string, int, int) {
	total := len(l.prefix)
	for _, item := range l.items {
		total += len(item)
	}
	if len(l.items) == 0 {
		lines, _ := windowLines(l.prefix, 0, height)
		return lines, 0, total
	}
	selected := clampInt(l.selected, 0, len(l.items)-1)
	lines := make([]string, 0, height)
	if len(l.prefix) < height {
		lines = append(lines, l.prefix...)
	}
	room := height - len(lines)
	start := selected
	needed := len(l.items[selected])
	for start > 0 && needed+len(l.items[start-1]) <= room {
		start--
		needed += len(l.items[start])
	}
	for i := start; i < len(l.items) && len(lines) < height; i++ {
		lines = append(lines, l.items[i]...)
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return lines, start, total
}

// previewPosition describes the source line range covered by the visible
// preview screen lines.
func (m model) previewPosition(origin []int, offset, visible int) string {
	start := clampInt(offset, 0, len(origin))
	end := clampInt(offset+visible, start, len(origin))
	if start >= end {
		return ""
	}
	total := origin[len(origin)-1] + 1
	return fmt.Sprintf("lines %d-%d / %d", origin[start]+1, origin[end-1]+1, total)
}

// renderResizeHint replaces every page below the minimum layout size. The exit
// shortcut of the current page is reserved first; the explanation and the title
// use whatever remains, and the title is dropped before the explanation.
func renderResizeHint(p page, width, height int) string {
	if height <= 0 {
		return ""
	}
	help := layoutTokens(p.exit, width)
	if len(help) > height {
		help = help[:height]
	}
	lines := make([]string, 0, height)
	remaining := height - len(help)
	if remaining > 0 {
		message := fmt.Sprintf("Terminal too small (%dx%d). Resize to at least %dx%d.",
			width, height, minimumLayoutWidth, minimumLayoutHeight)
		messageLines := wrapText(message, width)
		if p.title != "" && remaining >= len(messageLines)+1 {
			lines = append(lines, truncateLine(styleTitle.Render(p.title), width))
		}
		room := remaining - len(lines)
		if len(messageLines) > room {
			messageLines = clipLines(messageLines, room, width)
		}
		lines = append(lines, messageLines...)
	}
	lines = append(lines, help...)
	return joinLines(lines, width)
}
