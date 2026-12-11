package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type layoutKind int

const (
	layoutSmall layoutKind = iota
	layoutWide
	layoutMedium
	layoutCompact
)

type frameLayout struct {
	kind          layoutKind
	width         int
	height        int
	contentWidth  int
	contentHeight int
	headerHeight  int
	promptHeight  int
	footerHeight  int
	bodyWidth     int
	bodyHeight    int
	mainWidth     int
	queueWidth    int
	queueHeight   int
	detailWidth   int
	detailHeight  int
	contextWidth  int
	contextHeight int
}

const (
	minWidth           = 56
	minHeight          = 16
	wideWidth          = 110
	contextOutputWidth = 132
	mediumWidth        = 80
	rootPadX           = 0
	rootPadY           = 0
	nameHeaderHeight   = 1
	footerHeight       = 1
	bodyGap            = 0
	paneGap            = 1
)

func (m Model) layout() frameLayout {
	width := m.width
	height := m.height
	if width <= 0 {
		width = 120
	}
	if height <= 0 {
		height = 36
	}
	layout := frameLayout{
		width:         width,
		height:        height,
		contentWidth:  max(1, width-rootPadX*2),
		contentHeight: max(1, height-rootPadY*2),
		headerHeight:  nameHeaderHeight,
		footerHeight:  footerHeight,
	}
	if width < minWidth || height < minHeight {
		layout.kind = layoutSmall
		return layout
	}
	layout.promptHeight = 3
	if layout.contentHeight >= 20 {
		layout.promptHeight = 4
	}
	if layout.contentHeight >= 25 {
		layout.promptHeight = 5
	}
	if capHeight := max(1, layout.contentHeight/5); layout.promptHeight > capHeight {
		layout.promptHeight = capHeight
	}
	layout.bodyWidth = layout.contentWidth
	layout.bodyHeight = max(1, layout.contentHeight-layout.headerHeight-layout.promptHeight-layout.footerHeight)
	layout.mainWidth = layout.bodyWidth

	switch {
	case width >= wideWidth:
		layout.kind = layoutWide
		if width >= contextOutputWidth && m.hasContextOutput(layout.contentWidth, layout.promptHeight) {
			layout.contextWidth = min(34, max(28, layout.contentWidth*22/100))
			layout.contextHeight = layout.bodyHeight
			layout.mainWidth = max(40, layout.contentWidth-layout.contextWidth-paneGap)
		}
		queueWidth := layout.mainWidth * 44 / 100
		queueWidth = min(60, max(44, queueWidth))
		maxQueue := layout.mainWidth * 50 / 100
		if queueWidth > maxQueue {
			queueWidth = maxQueue
		}
		available := layout.mainWidth - paneGap
		layout.queueWidth = queueWidth
		layout.detailWidth = max(24, available-queueWidth)
		layout.queueHeight = layout.bodyHeight
		layout.detailHeight = layout.bodyHeight
	case width >= mediumWidth:
		layout.kind = layoutMedium
		available := max(2, layout.bodyHeight-paneGap)
		layout.queueWidth = layout.bodyWidth
		layout.detailWidth = layout.bodyWidth
		layout.queueHeight = max(5, available*11/20)
		if layout.queueHeight > available-4 {
			layout.queueHeight = max(3, available-4)
		}
		layout.detailHeight = max(1, available-layout.queueHeight)
	default:
		layout.kind = layoutCompact
		layout.queueWidth = layout.bodyWidth
		layout.detailWidth = layout.bodyWidth
		layout.queueHeight = layout.bodyHeight
		layout.detailHeight = layout.bodyHeight
	}
	return layout
}

// View implements tea.Model. Bloom always runs in the alternate screen.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	layout := m.layout()
	if layout.kind == layoutSmall {
		return smallStyle.Width(layout.width).Height(layout.height).Render(
			lipgloss.Place(layout.width, layout.height, lipgloss.Center, lipgloss.Center, "Peony needs a little more room to bloom."),
		)
	}

	header := m.headerView(layout)
	body := m.bodyView(layout)
	parts := []string{header, body}
	parts = append(parts, m.promptBarView(layout))
	parts = append(parts, m.footerView(layout))
	content := lipgloss.JoinVertical(lipgloss.Left, parts...)
	content = lipgloss.Place(layout.contentWidth, layout.contentHeight, lipgloss.Left, lipgloss.Top, content)
	return rootStyle.Width(layout.contentWidth).Height(layout.contentHeight).Render(content)
}

func (m Model) bodyView(layout frameLayout) string {
	switch m.mode {
	case ModeCapture:
		return m.captureView(layout)
	case ModeTend:
		return m.tendView(layout)
	case ModeHelp:
		return m.helpView(layout)
	default:
		return m.browseView(layout)
	}
}

func (m Model) browseView(layout frameLayout) string {
	if layout.kind == layoutCompact {
		if m.outputPanelOpen() {
			return m.outputView(layout.bodyWidth, layout.bodyHeight)
		}
		if m.focus == FocusDetail {
			return m.detailView(layout.detailWidth, layout.detailHeight)
		}
		return m.queueView(layout.queueWidth, layout.queueHeight)
	}
	if layout.kind == layoutMedium {
		detail := m.detailView(layout.detailWidth, layout.detailHeight)
		if m.outputPanelOpen() {
			detail = m.outputView(layout.detailWidth, layout.detailHeight)
		}
		return lipgloss.JoinVertical(
			lipgloss.Left,
			m.queueView(layout.queueWidth, layout.queueHeight),
			strings.Repeat(" ", paneGap),
			detail,
		)
	}
	main := lipgloss.JoinHorizontal(
		lipgloss.Top,
		m.queueView(layout.queueWidth, layout.queueHeight),
		strings.Repeat(" ", paneGap),
		m.detailView(layout.detailWidth, layout.detailHeight),
	)
	if layout.contextWidth == 0 {
		return main
	}
	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		main,
		strings.Repeat(" ", paneGap),
		m.outputView(layout.contextWidth, layout.contextHeight),
	)
}

func (m Model) queueVisibleItems() int {
	layout := m.layout()
	rowsHeight := layout.queueHeight - paneStyle.GetVerticalFrameSize() - 1 // queue title
	return max(1, rowsHeight/2)
}

func (m Model) detailVisibleLines() int {
	layout := m.layout()
	return max(1, layout.detailHeight-paneStyle.GetVerticalFrameSize())
}
