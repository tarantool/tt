package top

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type row struct {
	name     string
	endpoint string
}

const endpointMinWidth = 36

type model struct {
	rows   []row
	width  int
	height int
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch event := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = event.Width
		m.height = event.Height
	case tea.KeyPressMsg:
		switch event.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}

	return m, nil
}

func (m model) View() tea.View {
	view := tea.NewView(m.screenContent())

	view.AltScreen = true

	return view
}

func (m model) screenContent() string {
	showEndpoint := m.width == 0 || m.width >= endpointMinWidth

	header := "NAME"
	if showEndpoint {
		header = "NAME           ENDPOINT"
	}

	lines := []string{"tt top", "", header}

	const quitHint = "q to quit"

	footer := []string{"", quitHint}
	fixedLines := len(lines) + len(footer)

	if m.height > 0 && m.height < fixedLines {
		return quitHint
	}

	rowCount := len(m.rows)
	if m.height > 0 {
		rowCount = min(rowCount, m.height-fixedLines)
	}

	for _, item := range m.rows[:rowCount] {
		line := item.name
		if showEndpoint {
			line = fmt.Sprintf("%-14s %s", item.name, item.endpoint)
		}

		lines = append(lines, line)
	}

	lines = append(lines, footer...)

	return strings.Join(lines, "\n")
}
