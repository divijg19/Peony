package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/divijg19/peony/internal/core"
)

func (m Model) promptBarView(layout frameLayout) string {
	prompt, _ := m.promptContent(layout.contentWidth)
	return renderPromptBar(promptBarStyle, layout.contentWidth, layout.promptHeight, prompt)
}

func (m Model) footerView(layout frameLayout) string {
	_, hints := m.promptContent(layout.contentWidth)
	if m.focus == FocusOutput {
		hints = outputKeyHints
	} else if m.hasOutput() && m.mode == ModeBrowse {
		hints = append([]keyHint{}, hints...)
		hints = append(hints, keyHint{Key: "ctrl+o", Label: "output"})
	}
	keys := m.keyLegend(hints, layout.contentWidth-footerStyle.GetHorizontalFrameSize())
	return renderRailRow(footerStyle, layout.contentWidth, keys)
}

func (m Model) promptContent(width int) (string, []keyHint) {
	switch m.mode {
	case ModeSearch:
		return m.searchPrompt(width), searchKeyHints
	case ModeCommand:
		return m.commandPrompt(width), commandKeyHints
	case ModeFilter:
		return m.filterPrompt(width), filterKeyHints
	case ModeReleaseConfirm:
		return m.releasePrompt(width), releaseKeyHints
	case ModeCapture:
		return m.capturePrompt(), captureKeyHints
	case ModeTend:
		return m.tendPrompt(), tendKeyHints
	case ModeHelp:
		return "Key guidance for this view.", helpKeyHints
	default:
		return m.idlePrompt(width), browseKeyHints
	}
}

func (m Model) idlePrompt(width int) string {
	lines := []string{
		promptLabelStyle.Render("Bloom") + "  " +
			keyStyle.Render("/") + " " + keyDescStyle.Render("search") + "  " +
			keyStyle.Render(":") + " " + keyDescStyle.Render("command") + "  " +
			m.primaryActionChip(),
	}
	if status := strings.TrimSpace(m.status); status != "" {
		lines = append(lines, oneLine(status, max(12, width-4)))
	} else if m.hasOutput() {
		lines = append(lines, m.outputPreview(width))
	} else if m.query != "" {
		lines = append(lines, "Search active: "+oneLine(m.query, max(12, width-17)))
	} else {
		lines = append(lines, m.browsePrompt())
	}
	lines = append(lines, m.showingLine(width))
	return strings.Join(lines, "\n")
}

func (m Model) browsePrompt() string {
	status := strings.TrimSpace(m.status)
	if status != "" {
		return status
	}
	item, ok := m.selectedItem()
	if !ok {
		return m.emptyText()
	}
	return fmt.Sprintf("Move gently. Open #%d when you want a closer look.", item.Thought.ID)
}

func (m Model) searchPrompt(width int) string {
	inputWidth := max(12, width-lipgloss.Width("Search  ")-4)
	value := m.search.Value()
	if strings.TrimSpace(value) == "" {
		value = "search thoughts, states, notes, or ids"
	}
	lines := []string{promptLabelStyle.Render("Search") + "  " + oneLine(value+"_", inputWidth)}
	if status := strings.TrimSpace(m.status); status != "" {
		lines = append(lines, oneLine(status, max(12, width-4)))
	}
	lines = append(lines, m.showingLine(width))
	return strings.Join(lines, "\n")
}

func (m Model) commandPrompt(width int) string {
	inputWidth := max(12, width-lipgloss.Width("Command  ")-4)
	value := m.command.Value()
	if strings.TrimSpace(value) == "" {
		value = "type a Bloom command"
	}
	lines := []string{promptLabelStyle.Render("Command") + "  " + oneLine(value+"_", inputWidth)}
	if status := strings.TrimSpace(m.status); status != "" {
		lines = append(lines, oneLine(status, max(12, width-4)))
	} else if m.hasOutput() {
		lines = append(lines, m.outputPreview(width))
	} else {
		lines = append(lines, "Try help, view archived, add \"a thought\", tend 1, or release 1.")
	}
	lines = append(lines, m.showingLine(width))
	return strings.Join(lines, "\n")
}

func (m Model) filterPrompt(width int) string {
	parts := make([]string, 0, len(filterKinds))
	for i, kind := range filterKinds {
		label := kind.label()
		if i == m.filterIndex {
			label = "[" + label + "]"
		}
		parts = append(parts, label)
	}
	return strings.Join([]string{
		promptLabelStyle.Render("Showing") + "  " + strings.Join(parts, "  "),
		m.showingLine(width),
	}, "\n")
}

func (m Model) capturePrompt() string {
	if strings.TrimSpace(m.status) != "" {
		return m.status
	}
	return "Hold the thought in its original shape."
}

func (m Model) tendPrompt() string {
	if strings.TrimSpace(m.status) != "" {
		return m.status
	}
	if m.tendFocus == 1 {
		return "Add a note if one belongs with this tending."
	}
	return "Revise softly, then decide what comes next."
}

func (m Model) primaryActionChip() string {
	item, ok := m.selectedItem()
	if !ok {
		return keyStyle.Render("a") + " " + keyDescStyle.Render("capture")
	}
	if item.Ready {
		return keyStyle.Render("t") + " " + keyDescStyle.Render("tend")
	}
	if item.Thought.CurrentState == core.StateTended {
		return keyStyle.Render("r/e") + " " + keyDescStyle.Render("resolve")
	}
	return keyStyle.Render("enter") + " " + keyDescStyle.Render("inspect")
}

func (m Model) outputPreview(width int) string {
	title := strings.TrimSpace(m.output.Title)
	if title == "" {
		title = "Output"
	}
	preview := ""
	for _, line := range m.output.Lines {
		if strings.TrimSpace(line) != "" {
			preview = line
			break
		}
	}
	if preview == "" {
		preview = title
	}
	if m.outputPanelOpen() {
		return oneLine(title+": "+preview+"  Ctrl+O focuses output.", max(12, width-4))
	}
	return oneLine(title+": "+preview, max(12, width-4))
}

func (m Model) releasePrompt(width int) string {
	const consequence = "This deletes the thought and its history."
	question := fmt.Sprintf("Release #%d permanently?", m.pendingRelease.ID)
	preview := oneLine(m.pendingRelease.Content, max(10, width-len(question)-len(consequence)-2))
	return question + " " + preview + " " + consequence
}

func (m Model) keyLegend(hints []keyHint, width int) string {
	if len(hints) == 0 {
		return ""
	}
	if len(hints) > 8 {
		return m.plainKeyLegend(hints, width)
	}
	parts := make([]string, 0, len(hints))
	for _, hint := range hints {
		parts = append(parts, keyStyle.Render(hint.Key)+" "+keyDescStyle.Render(hint.Label))
	}
	line := strings.Join(parts, "  ")
	if lipgloss.Width(line) <= width {
		return line
	}
	return m.plainKeyLegend(hints, width)
}

func (m Model) plainKeyLegend(hints []keyHint, width int) string {
	plain := make([]string, 0, len(hints))
	for _, hint := range hints {
		plain = append(plain, hint.Key+" "+hint.Label)
	}
	return oneLine(strings.Join(plain, "  "), width)
}

func (m Model) hasContextOutput(width, promptHeight int) bool {
	if width < contextOutputWidth || !m.hasOutput() || !m.output.Open {
		return false
	}
	return m.outputNeedsPanel(width, promptHeight)
}

func (m Model) outputPanelOpen() bool {
	if !m.hasOutput() || !m.output.Open {
		return false
	}
	layout := m.layout()
	return m.outputNeedsPanel(layout.contentWidth, layout.promptHeight)
}

func (m Model) outputNeedsPanel(width, promptHeight int) bool {
	if !m.hasOutput() {
		return false
	}
	panelWidth := min(34, max(28, width*22/100))
	if width < contextOutputWidth {
		panelWidth = width
	}
	innerWidth := max(12, panelWidth-outputStyle.GetHorizontalFrameSize())
	promptLines := max(1, promptHeight-promptBarStyle.GetVerticalFrameSize())
	lines := m.outputViewLines(innerWidth)
	return len(lines) > promptLines+1
}
