package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"github.com/divijg19/peony/internal/app"
	"github.com/divijg19/peony/internal/config"
	"github.com/divijg19/peony/internal/core"
)

type Mode int

const (
	ModeBrowse Mode = iota
	ModeCapture
	ModeTend
	ModeSearch
	ModeCommand
	ModeFilter
	ModeHelp
	ModeReleaseConfirm
)

type PaneFocus int

const (
	FocusQueue PaneFocus = iota
	FocusDetail
	FocusPrompt
	FocusOutput
)

type OutputKind string

const (
	OutputCommand OutputKind = "command"
	OutputSearch  OutputKind = "search"
	OutputHelp    OutputKind = "help"
	OutputStatus  OutputKind = "status"
	OutputWarning OutputKind = "warning"
	OutputError   OutputKind = "error"
)

type CommandResult struct {
	Title        string
	Lines        []string
	Kind         OutputKind
	Source       string
	ScrollOffset int
	Open         bool
}

type FilterKind int

const (
	FilterReady FilterKind = iota
	FilterResting
	FilterAll
)

var filterKinds = []FilterKind{FilterReady, FilterResting, FilterAll}

// Run opens Bloom, Peony's full-screen terminal space.
func Run() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tui: config: %v\n", err)
		return 1
	}

	service, closeFn, err := app.OpenDefault()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tui: %v\n", err)
		return 1
	}
	defer closeFn()
	service.SetSettleDuration(config.SettleDuration(cfg))

	program := tea.NewProgram(NewModel(service))
	if _, err := program.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tui: %v\n", err)
		return 1
	}
	return 0
}

// NewModel creates the Bubble Tea model. It is exported for tests and future embedding.
func NewModel(service *app.Service) Model {
	m := Model{
		service: service,
		mode:    ModeBrowse,
		focus:   FocusQueue,
		filter:  FilterReady,
	}
	m.addBox = textarea.New()
	m.addBox.Placeholder = "What would you like to hold?"
	m.addBox.SetWidth(60)
	m.addBox.SetHeight(8)

	m.tendContent = textarea.New()
	m.tendContent.SetWidth(60)
	m.tendContent.SetHeight(8)

	m.tendNote = textarea.New()
	m.tendNote.Placeholder = "Optional note"
	m.tendNote.SetWidth(60)
	m.tendNote.SetHeight(4)

	m.search = textinput.New()
	m.search.Placeholder = "search thoughts, states, notes, or ids"
	m.search.CharLimit = 120
	m.search.SetWidth(44)

	m.command = textinput.New()
	m.command.Placeholder = "type a Bloom command"
	m.command.CharLimit = 120
	m.command.SetWidth(44)

	m.reloadPreserving(0)
	m.ensureUsableSelection()
	return m
}

// Model holds the state for Bloom.
type Model struct {
	service *app.Service

	mode   Mode
	width  int
	height int
	focus  PaneFocus

	filter         FilterKind
	filterIndex    int
	query          string
	status         string
	output         CommandResult
	pendingRelease core.Thought

	selected     int
	queueOffset  int
	detailOffset int
	detailEvents []core.Event

	snapshot app.BloomSnapshot

	addBox      textarea.Model
	tendContent textarea.Model
	tendNote    textarea.Model
	tendFocus   int
	tendTarget  core.Thought
	editSession uint64
	search      textinput.Model
	command     textinput.Model

	searchHistory       []string
	searchHistoryIndex  int
	commandHistory      []string
	commandHistoryIndex int
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tickReadiness()
}

type readinessTick time.Time

type clipboardPaste struct {
	session uint64
	field   int
	text    string
	err     error
}

func tickReadiness() tea.Cmd {
	return tea.Tick(time.Second, func(now time.Time) tea.Msg { return readinessTick(now) })
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case clipboardPaste:
		if m.editSession != msg.session || m.tendFocus != msg.field || m.activeTextArea() == nil {
			return m, nil
		}
		if msg.err != nil {
			m.status = fmt.Sprintf("Clipboard: %v", msg.err)
			return m, nil
		}
		return m.updateInput(tea.PasteMsg{Content: msg.text})
	case readinessTick:
		if !m.snapshot.NextReadyAt.IsZero() && !time.Time(msg).Before(m.snapshot.NextReadyAt) {
			m.reloadPreserving(m.selectedID())
		}
		return m, tickReadiness()
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeInputs()
		m.ensureQueueVisible()
		return m, nil
	case tea.KeyPressMsg:
		switch m.mode {
		case ModeCapture:
			return m.updateCapture(msg)
		case ModeSearch:
			return m.updateSearch(msg)
		case ModeCommand:
			return m.updateCommand(msg)
		case ModeTend:
			return m.updateTend(msg)
		case ModeFilter:
			return m.updateFilter(msg)
		case ModeHelp:
			return m.updateHelp(msg)
		case ModeReleaseConfirm:
			return m.updateReleaseConfirm(msg)
		default:
			return m.updateBrowse(msg)
		}
	}
	return m.updateInput(msg)
}

func (m Model) updateInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if area := m.activeTextArea(); area != nil {
		switch input := msg.(type) {
		case tea.KeyPressMsg:
			if input.String() == "ctrl+v" {
				session, field := m.editSession, m.tendFocus
				return m, func() tea.Msg {
					text, err := clipboard.ReadAll()
					return clipboardPaste{session: session, field: field, text: text, err: err}
				}
			}
		case tea.PasteMsg:
			// Test with a separate widget: Update can remove a selection and
			// insert only part of a paste when the widget's limit is reached.
			remaining := area.Value()
			if area.HasSelection() {
				remaining = strings.Replace(remaining, area.SelectedText(), "", 1)
			}
			probe := textarea.New()
			probe.CharLimit = area.CharLimit
			probe.SetValue(remaining + input.Content)
			if probe.Value() != remaining+input.Content {
				m.status = "Paste not inserted: Bloom can't preserve this text."
				return m, nil
			}
			m.status = ""
		}
		*area, cmd = area.Update(msg)
		return m, cmd
	}
	switch m.mode {
	case ModeSearch:
		m.search, cmd = m.search.Update(msg)
	case ModeCommand:
		m.command, cmd = m.command.Update(msg)
	}
	return m, cmd
}

func (m *Model) activeTextArea() *textarea.Model {
	switch m.mode {
	case ModeCapture:
		return &m.addBox
	case ModeTend:
		if m.tendFocus == 0 {
			return &m.tendContent
		}
		return &m.tendNote
	default:
		return nil
	}
}

func (m Model) updateBrowse(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.focus == FocusOutput {
		return m.updateOutputFocus(msg)
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.output.Open {
			m.closeOutput()
			m.status = "Output closed."
		} else {
			m.focus = FocusQueue
			m.status = ""
		}
	case "?":
		m.mode = ModeHelp
		m.status = ""
	case "tab":
		if m.hasSelection() {
			m.toggleFocus()
		}
	case "enter":
		if m.hasSelection() {
			m.focus = FocusDetail
			m.status = "Detail focused. Tab returns to the queue."
		}
	case "down", "j":
		m.moveSelection(1)
	case "up", "k":
		m.moveSelection(-1)
	case "home":
		m.selectIndex(0)
	case "end":
		m.selectIndex(len(m.snapshot.Thoughts) - 1)
	case "ctrl+d":
		if m.focus == FocusDetail {
			m.scrollDetail(6)
		} else {
			m.moveSelection(5)
		}
	case "ctrl+u":
		if m.focus == FocusDetail {
			m.scrollDetail(-6)
		} else {
			m.moveSelection(-5)
		}
	case "ctrl+o":
		m.openOutputFocus()
	case "right", "l":
		m.applyFilterIndex((m.filter.index() + 1) % len(filterKinds))
	case "left", "h":
		idx := m.filter.index() - 1
		if idx < 0 {
			idx = len(filterKinds) - 1
		}
		m.applyFilterIndex(idx)
	case "R":
		if m.reloadPreserving(m.selectedID()) {
			m.status = "Bloom refreshed."
		}
	case "a":
		m.startCapture()
	case "/":
		m.mode = ModeSearch
		m.focus = FocusPrompt
		m.search.SetValue(m.query)
		m.search.Focus()
		m.searchHistoryIndex = len(m.searchHistory)
		m.status = ""
	case ":":
		m.mode = ModeCommand
		m.focus = FocusPrompt
		m.command.SetValue("")
		m.command.Focus()
		m.commandHistoryIndex = len(m.commandHistory)
		m.status = ""
	case "f":
		m.mode = ModeFilter
		m.focus = FocusPrompt
		m.filterIndex = m.filter.index()
		m.status = ""
	case "t":
		m.startTend()
	case "r":
		m.restSelected()
	case "e":
		m.evolveSelected()
	case "x":
		if item, ok := m.selectedItem(); ok {
			m.confirmRelease(item.Thought)
		} else {
			m.status = "No thought selected."
		}
	case "A":
		m.archiveSelected()
	}
	return m, nil
}

func (m *Model) startCapture() {
	m.editSession++
	m.mode = ModeCapture
	m.focus = FocusPrompt
	m.addBox.Reset()
	m.addBox.Focus()
	m.status = ""
}

func (m Model) updateCapture(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.addBox.Blur()
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.status = "Capture cancelled."
		return m, nil
	case "ctrl+s":
		id, err := m.service.Capture(m.addBox.Value())
		if err != nil {
			m.status = err.Error()
			return m, nil
		}
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.addBox.Blur()
		m.refreshAfterChange(id, fmt.Sprintf("Saved as #%d.", id))
		return m, nil
	}

	return m.updateInput(msg)
}

func (m Model) updateSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.search.Blur()
		m.status = "Search cancelled."
		return m, nil
	case "enter":
		m.query = strings.TrimSpace(m.search.Value())
		m.pushSearchHistory(m.query)
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.search.Blur()
		if !m.reloadPreserving(0) {
			return m, nil
		}
		if m.query == "" {
			m.status = "Search cleared."
			m.clearOutput()
		} else if len(m.snapshot.Thoughts) == 0 {
			m.status = "No matching thought found. Nothing is wrong."
			m.setOutput("Search", []string{fmt.Sprintf("No matches for %q.", m.query), "Archived thoughts stay hidden from Bloom search unless you ask for them through view archived."}, OutputSearch, "search", true)
		} else {
			m.status = "Search applied."
			m.setOutput("Search", []string{fmt.Sprintf("%d result(s) for %q.", len(m.snapshot.Thoughts), m.query)}, OutputSearch, "search", false)
		}
		return m, nil
	case "ctrl+u":
		m.search.SetValue("")
	case "up":
		m.recallSearchHistory(-1)
		return m, nil
	case "down":
		m.recallSearchHistory(1)
		return m, nil
	}

	return m.updateInput(msg)
}

func (m Model) updateCommand(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.command.Blur()
		m.status = "Command cancelled."
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.command.Value())
		m.command.Blur()
		if value == "" {
			m.mode = ModeBrowse
			m.focus = FocusQueue
			m.status = "Command is empty."
		} else {
			m.pushCommandHistory(value)
			m.runCommand(value)
		}
		return m, nil
	case "ctrl+u":
		m.command.SetValue("")
	case "up":
		m.recallCommandHistory(-1)
		return m, nil
	case "down":
		m.recallCommandHistory(1)
		return m, nil
	}

	return m.updateInput(msg)
}

func (m Model) updateOutputFocus(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+o":
		m.closeOutput()
		m.status = "Output closed."
	case "tab":
		if m.hasSelection() {
			m.focus = FocusDetail
		} else {
			m.focus = FocusQueue
		}
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		m.scrollOutput(-1)
	case "down", "j":
		m.scrollOutput(1)
	case "ctrl+u", "pgup":
		m.scrollOutput(-6)
	case "ctrl+d", "pgdown":
		m.scrollOutput(6)
	case "home":
		m.output.ScrollOffset = 0
	case "end":
		m.output.ScrollOffset = m.maxOutputOffset()
	}
	return m, nil
}

func (m Model) updateFilter(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.status = "Showing unchanged."
	case "right", "l", "down", "j":
		m.filterIndex = (m.filterIndex + 1) % len(filterKinds)
	case "left", "h", "up", "k":
		m.filterIndex--
		if m.filterIndex < 0 {
			m.filterIndex = len(filterKinds) - 1
		}
	case "enter":
		m.applyFilterIndex(m.filterIndex)
		m.mode = ModeBrowse
		m.focus = FocusQueue
	}
	return m, nil
}

func (m Model) updateHelp(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "?", "q", "enter":
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.status = ""
	}
	return m, nil
}

func (m Model) updateTend(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.tendTarget = core.Thought{}
		m.tendContent.Blur()
		m.tendNote.Blur()
		m.status = "Tend cancelled."
		return m, nil
	case "tab":
		m.tendFocus = (m.tendFocus + 1) % 2
		m.focusTendInput()
		return m, nil
	case "ctrl+s":
		id := m.tendTarget.ID
		noteValue := strings.TrimSpace(m.tendNote.Value())
		var note *string
		if noteValue != "" {
			note = &noteValue
		}
		if err := m.service.Tend(m.tendTarget, m.tendContent.Value(), note); err != nil {
			m.status = err.Error()
			return m, nil
		}
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.tendTarget = core.Thought{}
		m.tendContent.Blur()
		m.tendNote.Blur()
		m.refreshAfterChange(id, "Thought tended.")
		return m, nil
	}

	return m.updateInput(msg)
}

func (m Model) updateReleaseConfirm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		id := m.pendingRelease.ID
		m.pendingRelease = core.Thought{}
		m.mode = ModeBrowse
		m.focus = FocusQueue
		oldIndex := m.selected
		if err := m.service.ReleasePermanent(id); err != nil {
			m.status = err.Error()
			return m, nil
		}
		selectedID := m.selectedID()
		if m.refreshAfterChange(selectedID, fmt.Sprintf("Released #%d permanently.", id)) && selectedID == id {
			m.selectIndex(oldIndex)
		}
	case "n", "N", "esc":
		m.mode = ModeBrowse
		m.focus = FocusQueue
		m.pendingRelease = core.Thought{}
		m.status = "Release cancelled."
	}
	return m, nil
}

func (m *Model) confirmRelease(thought core.Thought) {
	m.pendingRelease = thought
	m.mode = ModeReleaseConfirm
	m.focus = FocusPrompt
	m.status = ""
}

func (m *Model) startTend() {
	item, ok := m.selectedItem()
	if !ok {
		m.status = "No thought selected."
		return
	}
	if !item.Ready {
		m.status = "This thought is still settling."
		return
	}
	m.editThought(item.Thought)
}

func (m *Model) editThought(thought core.Thought) bool {
	m.tendContent.SetValue(thought.Content)
	if m.tendContent.Value() != thought.Content {
		m.status = fmt.Sprintf("Bloom can't preserve this thought. Use peony tend %d.", thought.ID)
		return false
	}
	m.editSession++
	m.mode = ModeTend
	m.focus = FocusPrompt
	m.tendTarget = thought
	m.tendFocus = 0
	m.tendNote.Reset()
	m.focusTendInput()
	m.status = ""
	return true
}

func (m *Model) restSelected() {
	item, ok := m.selectedItem()
	if !ok {
		return
	}
	if item.Thought.CurrentState != core.StateTended {
		m.status = "Only a tended thought can be rested."
		return
	}
	if err := m.service.Rest(item.Thought.ID, nil); err != nil {
		m.status = err.Error()
		return
	}
	m.refreshAfterChange(item.Thought.ID, "Returned to rest.")
}

func (m *Model) evolveSelected() {
	item, ok := m.selectedItem()
	if !ok {
		return
	}
	if err := m.service.Evolve(item.Thought.ID); err != nil {
		m.status = err.Error()
		return
	}
	m.refreshAfterChange(item.Thought.ID, "Marked evolved.")
}

func (m *Model) archiveSelected() {
	item, ok := m.selectedItem()
	if !ok {
		return
	}
	if err := m.service.Archive(item.Thought.ID); err != nil {
		m.status = err.Error()
		return
	}
	m.refreshAfterChange(item.Thought.ID, "Remembered.")
}

func (m *Model) refreshAfterChange(id int64, success string) bool {
	ok := m.reloadPreserving(id)
	if ok {
		m.status = success
	} else {
		m.status = success + " Refresh failed: " + m.status
	}
	return ok
}

func (m *Model) reloadPreserving(id int64) bool {
	if id == 0 {
		id = m.selectedID()
	}
	snapshot, err := m.service.SnapshotBloom(m.filter.appFilter(), m.query)
	if err != nil {
		m.status = err.Error()
		return false
	}
	m.snapshot = snapshot
	if id != 0 {
		for i, item := range m.snapshot.Thoughts {
			if item.Thought.ID == id {
				m.selected = i
				m.detailOffset = 0
				m.ensureQueueVisible()
				return m.loadSelectedEvents()
			}
		}
	}
	m.ensureUsableSelection()
	return m.loadSelectedEvents()
}

func (m *Model) loadSelectedEvents() bool {
	m.detailEvents = nil
	id := m.selectedID()
	if id == 0 {
		return true
	}
	events, err := m.service.ThoughtEvents(id)
	if err != nil {
		m.status = err.Error()
		return false
	}
	m.detailEvents = events
	return true
}

func (m *Model) ensureUsableSelection() {
	if len(m.snapshot.Thoughts) == 0 {
		m.selected = 0
		m.queueOffset = 0
		m.detailOffset = 0
		return
	}
	if m.selected < 0 {
		m.selected = 0
	}
	if m.selected >= len(m.snapshot.Thoughts) {
		m.selected = len(m.snapshot.Thoughts) - 1
	}
	m.ensureQueueVisible()
}

func (m *Model) selectIndex(index int) {
	if len(m.snapshot.Thoughts) == 0 {
		m.selected = 0
		m.queueOffset = 0
		m.detailOffset = 0
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(m.snapshot.Thoughts) {
		index = len(m.snapshot.Thoughts) - 1
	}
	if m.selected != index {
		m.detailOffset = 0
		m.selected = index
		m.loadSelectedEvents()
	}
	m.ensureQueueVisible()
}

func (m *Model) moveSelection(delta int) {
	m.selectIndex(m.selected + delta)
}

func (m *Model) ensureQueueVisible() {
	visible := m.queueVisibleItems()
	if visible <= 0 || len(m.snapshot.Thoughts) == 0 {
		m.queueOffset = 0
		return
	}
	if m.selected < m.queueOffset {
		m.queueOffset = m.selected
	}
	if m.selected >= m.queueOffset+visible {
		m.queueOffset = m.selected - visible + 1
	}
	maxOffset := len(m.snapshot.Thoughts) - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.queueOffset > maxOffset {
		m.queueOffset = maxOffset
	}
	if m.queueOffset < 0 {
		m.queueOffset = 0
	}
}

func (m *Model) scrollDetail(delta int) {
	layout := m.layout()
	innerWidth := max(12, layout.detailWidth-paneStyle.GetHorizontalFrameSize())
	lines := m.detailLines(innerWidth)
	visible := m.detailVisibleLines()
	maxOffset := len(lines) - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	m.detailOffset += delta
	if m.detailOffset < 0 {
		m.detailOffset = 0
	}
	if m.detailOffset > maxOffset {
		m.detailOffset = maxOffset
	}
}

func (m *Model) scrollOutput(delta int) {
	m.output.ScrollOffset += delta
	if m.output.ScrollOffset < 0 {
		m.output.ScrollOffset = 0
	}
	if maxOffset := m.maxOutputOffset(); m.output.ScrollOffset > maxOffset {
		m.output.ScrollOffset = maxOffset
	}
}

func (m Model) maxOutputOffset() int {
	layout := m.layout()
	width := layout.contextWidth
	height := layout.contextHeight
	if width == 0 {
		width = layout.detailWidth
		height = layout.detailHeight
	}
	if layout.kind == layoutCompact {
		width = layout.bodyWidth
		height = layout.bodyHeight
	}
	innerWidth := max(12, width-outputStyle.GetHorizontalFrameSize())
	innerHeight := max(3, height-outputStyle.GetVerticalFrameSize())
	lines := m.outputViewLines(innerWidth)
	maxOffset := len(lines) - innerHeight
	if maxOffset < 0 {
		return 0
	}
	return maxOffset
}

func (m *Model) setOutput(title string, lines []string, kind OutputKind, source string, open bool) {
	m.output = CommandResult{
		Title:  strings.TrimSpace(title),
		Lines:  compactOutputLines(lines),
		Kind:   kind,
		Source: strings.TrimSpace(source),
		Open:   open,
	}
}

func (m *Model) clearOutput() {
	m.output = CommandResult{}
	if m.focus == FocusOutput {
		m.focus = FocusQueue
	}
}

func (m *Model) closeOutput() {
	m.output.Open = false
	m.output.ScrollOffset = 0
	if m.focus == FocusOutput {
		m.focus = FocusQueue
	}
}

func (m *Model) openOutputFocus() {
	if !m.hasOutput() {
		m.status = "No output to open."
		return
	}
	layout := m.layout()
	if !m.outputNeedsPanel(layout.contentWidth, layout.promptHeight) {
		m.status = "Output fits in the prompt."
		return
	}
	m.output.Open = true
	m.focus = FocusOutput
	m.status = "Output focused."
}

func (m Model) hasOutput() bool {
	return len(m.output.Lines) > 0 || strings.TrimSpace(m.output.Title) != ""
}

func compactOutputLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, strings.TrimRight(line, " \t"))
	}
	return out
}

func (m *Model) pushSearchHistory(value string) {
	m.searchHistory = pushHistory(m.searchHistory, value)
	m.searchHistoryIndex = len(m.searchHistory)
}

func (m *Model) pushCommandHistory(value string) {
	m.commandHistory = pushHistory(m.commandHistory, value)
	m.commandHistoryIndex = len(m.commandHistory)
}

func pushHistory(history []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return history
	}
	if len(history) > 0 && history[len(history)-1] == value {
		return history
	}
	history = append(history, value)
	if len(history) > 50 {
		return history[len(history)-50:]
	}
	return history
}

func (m *Model) recallSearchHistory(delta int) {
	if len(m.searchHistory) == 0 {
		return
	}
	m.searchHistoryIndex = clampInt(m.searchHistoryIndex+delta, 0, len(m.searchHistory))
	if m.searchHistoryIndex == len(m.searchHistory) {
		m.search.SetValue("")
		return
	}
	m.search.SetValue(m.searchHistory[m.searchHistoryIndex])
}

func (m *Model) recallCommandHistory(delta int) {
	if len(m.commandHistory) == 0 {
		return
	}
	m.commandHistoryIndex = clampInt(m.commandHistoryIndex+delta, 0, len(m.commandHistory))
	if m.commandHistoryIndex == len(m.commandHistory) {
		m.command.SetValue("")
		return
	}
	m.command.SetValue(m.commandHistory[m.commandHistoryIndex])
}

func (m *Model) toggleFocus() {
	if m.focus == FocusDetail {
		m.focus = FocusQueue
		m.status = "Queue focused."
		return
	}
	m.focus = FocusDetail
	m.status = "Detail focused. Use Ctrl+D and Ctrl+U to scroll."
}

func (m *Model) applyFilterIndex(index int) {
	if index < 0 || index >= len(filterKinds) {
		index = 0
	}
	m.filterIndex = index
	m.filter = filterKinds[index]
	m.selected = 0
	m.queueOffset = 0
	m.detailOffset = 0
	m.status = "Showing " + strings.ToLower(m.filter.label()) + "."
	if m.reloadPreserving(0) && len(m.snapshot.Thoughts) == 0 && m.query != "" {
		m.status = "No matching thought found. Nothing is wrong."
	}
}

func (m *Model) focusTendInput() {
	if m.tendFocus == 0 {
		m.tendContent.Focus()
		m.tendNote.Blur()
		return
	}
	m.tendContent.Blur()
	m.tendNote.Focus()
}

func (m *Model) resizeInputs() {
	layout := m.layout()
	inputWidth := layout.bodyWidth - sheetStyle.GetHorizontalFrameSize()
	if inputWidth < 30 {
		inputWidth = 30
	}
	if inputWidth > 96 {
		inputWidth = 96
	}
	m.addBox.SetWidth(inputWidth)
	m.tendContent.SetWidth(inputWidth)
	m.tendNote.SetWidth(inputWidth)
	m.search.SetWidth(min(max(24, layout.contentWidth-16), 72))
	m.command.SetWidth(min(max(24, layout.contentWidth-16), 72))

	editorHeight := max(6, min(12, layout.bodyHeight/2))
	noteHeight := max(4, min(7, layout.bodyHeight/4))
	m.addBox.SetHeight(editorHeight)
	m.tendContent.SetHeight(editorHeight)
	m.tendNote.SetHeight(noteHeight)
}

func (m Model) selectedItem() (app.BloomThought, bool) {
	if m.selected < 0 || m.selected >= len(m.snapshot.Thoughts) {
		return app.BloomThought{}, false
	}
	return m.snapshot.Thoughts[m.selected], true
}

func (m Model) hasSelection() bool {
	_, ok := m.selectedItem()
	return ok
}

func (m Model) selectedID() int64 {
	item, ok := m.selectedItem()
	if !ok {
		return 0
	}
	return item.Thought.ID
}

func (f FilterKind) label() string {
	switch f {
	case FilterReady:
		return "Ready"
	case FilterResting:
		return "Resting"
	default:
		return "All"
	}
}

func (f FilterKind) appFilter() app.BloomFilterKind {
	switch f {
	case FilterReady:
		return app.BloomFilterReady
	case FilterResting:
		return app.BloomFilterResting
	default:
		return app.BloomFilterAll
	}
}

func (f FilterKind) index() int {
	for i, kind := range filterKinds {
		if kind == f {
			return i
		}
	}
	return 0
}

var _ tea.Model = Model{}
