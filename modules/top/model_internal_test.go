package top

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelViewRendersRows(t *testing.T) {
	t.Parallel()

	screen := model{
		rows: []row{
			{name: "instance1", endpoint: "127.0.0.1:3301"},
			{name: "instance2", endpoint: "127.0.0.1:3302"},
		},
	}

	content := screen.View().Content
	assert.Contains(t, content, "tt top")
	assert.Regexp(t, `(?m)^instance1 +127\.0\.0\.1:3301$`, content)
	assert.Regexp(t, `(?m)^instance2 +127\.0\.0\.1:3302$`, content)
}

func TestModelViewHidesEndpointInNarrowTerminal(t *testing.T) {
	t.Parallel()

	screen := model{
		rows: []row{
			{name: "instance1", endpoint: "127.0.0.1:3301"},
		},
	}

	resized, _ := screen.Update(tea.WindowSizeMsg{Width: 24, Height: 10})
	content := resized.View().Content

	assert.Contains(t, content, "instance1")
	assert.NotContains(t, content, "ENDPOINT")
	assert.NotContains(t, content, "127.0.0.1:3301")

	widened, _ := resized.Update(tea.WindowSizeMsg{Width: 80, Height: 10})

	content = widened.View().Content

	assert.Contains(t, content, "ENDPOINT")
	assert.Contains(t, content, "127.0.0.1:3301")
}

func TestModelViewKeepsQuitHintInShortTerminal(t *testing.T) {
	t.Parallel()

	screen := model{
		rows: []row{
			{name: "instance1", endpoint: "127.0.0.1:3301"},
			{name: "instance2", endpoint: "127.0.0.1:3302"},
			{name: "instance3", endpoint: "127.0.0.1:3303"},
		},
	}

	resized, _ := screen.Update(tea.WindowSizeMsg{Width: 80, Height: 6})
	view := resized.View()
	content := view.Content

	assert.True(t, view.AltScreen)
	assert.Contains(t, content, "instance1")
	assert.NotContains(t, content, "instance2")
	assert.NotContains(t, content, "instance3")
	assert.Contains(t, content, "q to quit")
	assert.LessOrEqual(t, len(strings.Split(content, "\n")), 6)

	shorter, _ := resized.Update(tea.WindowSizeMsg{Width: 80, Height: 3})
	compactView := shorter.View()
	assert.True(t, compactView.AltScreen)
	assert.Equal(t, "q to quit", compactView.Content)
}

func TestModelUpdateQuitsOnKeyPress(t *testing.T) {
	t.Parallel()

	screen := model{}

	for _, key := range []tea.Key{
		{Code: 'q', Text: "q"},
		{Code: 'c', Mod: tea.ModCtrl},
	} {
		t.Run(key.String(), func(t *testing.T) {
			_, cmd := screen.Update(tea.KeyPressMsg(key))

			require.NotNil(t, cmd)
			assert.IsType(t, tea.QuitMsg{}, cmd())
		})
	}
}
