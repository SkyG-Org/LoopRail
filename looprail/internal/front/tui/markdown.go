package tui

import (
	"strings"
	"sync"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
)

// markdowns are the renderers Markdown made, by style and width: making
// one parses its style, so a pane that redraws keeps it.
var markdowns sync.Map

// markdownRenderer is one renderer Markdown keeps. A glamour renderer keeps
// its state while it renders, so it renders one text at a time: two
// programs of one process, such as parallel tests, share it.
type markdownRenderer struct {
	mu sync.Mutex
	r  *glamour.TermRenderer
}

// Markdown is text, Markdown as a brief or an operator's answer holds it,
// drawn for a terminal width wide. Text that does not render comes back
// as it is.
func Markdown(text string, width int) string {
	width = max(width, 20)
	style := markdownStyle()
	type kept struct {
		style string
		width int
	}
	r, ok := markdowns.Load(kept{style, width})
	if !ok {
		made, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(width))
		if err != nil {
			return text
		}
		r, _ = markdowns.LoadOrStore(kept{style, width}, &markdownRenderer{r: made})
	}
	m := r.(*markdownRenderer)
	m.mu.Lock()
	out, err := m.r.Render(text)
	m.mu.Unlock()
	if err != nil {
		return text
	}
	return strings.Trim(out, "\n")
}

// markdownStyle is glamour's style without colour when the output package
// decided against colour, and its dark one otherwise. It never asks the
// terminal for its background, which would wait on a terminal that does not
// answer.
func markdownStyle() string {
	if !colour {
		return styles.NoTTYStyle
	}
	return styles.DarkStyle
}
