package cli

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

func press(p picker, keys ...tea.KeyType) picker {
	for _, k := range keys {
		m, _ := p.Update(tea.KeyMsg{Type: k})
		p = m.(picker)
	}
	return p
}

func TestPickerMovesAndPicks(t *testing.T) {
	runs := []runInfo{
		{Run: "x-aa", Looprail: "x", Inputs: map[string]any{"a": 1, "b": 2}},
		{Run: "x-bb", Looprail: "x"},
		{Run: "x-cc", Looprail: "x"},
	}
	p := newPicker(runs, ".", false)
	view := p.View()
	header, _ := runsTable(runs, ".", &ui.Out{})
	if !strings.Contains(view, "  "+header.text()) || !strings.Contains(view, "> x-aa") || !strings.Contains(view, "> ") {
		t.Errorf("view:\n%s", view)
	}
	p = press(p, tea.KeyDown, tea.KeyDown, tea.KeyDown, tea.KeyUp)
	if p.sel != 1 || !strings.Contains(p.View(), "> x-bb") || strings.Contains(p.View(), "> x-aa") {
		t.Errorf("sel %d, view:\n%s", p.sel, p.View())
	}
	picked := press(p, tea.KeyEnter)
	if !picked.picked || !picked.done || picked.sel != 1 || picked.View() != "" {
		t.Errorf("enter: %+v", picked)
	}
	if quit := press(p, tea.KeyEsc); quit.picked || !quit.done {
		t.Errorf("esc: %+v", quit)
	}
}

func TestPickerScrollsToTheSelectedRun(t *testing.T) {
	var runs []runInfo
	for _, n := range []string{"x-1", "x-2", "x-3", "x-4", "x-5"} {
		runs = append(runs, runInfo{Run: n, Looprail: "x", Inputs: map[string]any{"a": 1, "b": 2}})
	}
	m, _ := newPicker(runs, ".", false).Update(tea.WindowSizeMsg{Width: 200, Height: pickerChrome + 4})
	p := press(m.(picker), tea.KeyDown, tea.KeyDown, tea.KeyDown)
	view := p.View()
	if !strings.Contains(view, "> x-4") || strings.Contains(view, "x-1") || strings.Count(view, "\n") > pickerChrome+3 {
		t.Errorf("top %d, view:\n%s", p.top, view)
	}
	p = press(p, tea.KeyUp, tea.KeyUp, tea.KeyUp)
	if !strings.Contains(p.View(), "> x-1") {
		t.Errorf("back up, view:\n%s", p.View())
	}
}
