package tui

import "charm.land/lipgloss/v2"

var (
	rootStyle         = lipgloss.NewStyle().Padding(rootPadY, rootPadX).Background(lipgloss.Color("235"))
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("223"))
	activeLabelStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("223"))
	metaStrongStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("187"))
	subtleStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("248"))
	keyStyle          = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("239")).Padding(0, 1)
	keyDescStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("251"))
	promptBarStyle    = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("180")).Foreground(lipgloss.Color("252")).Padding(0, 1)
	footerStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Background(lipgloss.Color("234")).Padding(0, 1)
	outputStyle       = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("238")).Padding(0, 1)
	activeOutputStyle = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("180")).Padding(0, 1)
	bodyTextStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	labelStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("187"))
	promptLabelStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("223"))
	countStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Background(lipgloss.Color("239")).Padding(0, 1)
	rowTitleStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	selectedStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("235")).Background(lipgloss.Color("180"))
	selectedMetaStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("236")).Background(lipgloss.Color("180"))
	paneStyle         = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("240")).Padding(0, 1)
	activePaneStyle   = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("180")).Padding(0, 1)
	sheetStyle        = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("240")).Padding(0, 1)
	smallStyle        = lipgloss.NewStyle()
)
