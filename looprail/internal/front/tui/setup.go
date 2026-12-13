package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The setup pane is the page's Setup, the Setup view: the looprail's
// named agents, each llm row with its harness and model, and its limits
// with their caps and the units that use and wait for each key. A row shows its harness by the
// name of its command and never its arguments, and no key or secret: the
// design event holds none.
func init() {
	panes.Register(PaneDef{Name: "setup", Place: PlaceView, Order: 100, Title: "Setup", Opens: setupOpens,
		New: func() Pane { return setupPane{} }})
}

// setupOpens says the design names agents or limits, or the run counts
// units against some.
func setupOpens(st *State) bool {
	d := st.Run.Design
	return d != nil && (len(d.Agents) > 0 || len(d.Limits) > 0) || len(st.Run.Limits) > 0
}

type setupPane struct{}

func (setupPane) Update(tea.Msg, *State) tea.Cmd { return nil }

func (setupPane) View(st *State, _, _ int) string {
	lines := []string{titleStyle.Render("Setup")}
	if d := st.Run.Design; d != nil && len(d.Agents) > 0 {
		lines = append(lines, "", "Agents")
		for _, a := range d.Agents {
			lines = append(lines, fmt.Sprintf("  %s (%s)", a.Name, a.Lifetime))
			for i, l := range a.LLM {
				lines = append(lines, fmt.Sprintf("    %d. %s", i+1, llmText(l)))
			}
		}
	}
	if limits := limitLines(st); len(limits) > 0 {
		lines = append(lines, "", "Limits")
		lines = append(lines, limits...)
	}
	return strings.Join(lines, "\n")
}

// llmText is an llm row's harness and model.
func llmText(l events.DesignLLM) string {
	harness := l.Provider
	if len(l.Command) > 0 {
		harness = l.Command[0]
	}
	if harness == "" {
		harness = "none"
	}
	model := l.Model
	if model == "" {
		model = "the harness's default"
	}
	return "harness " + harness + " · model " + model
}

// limitLines are the limits: each key of the design and of the run, with
// the cap the run counts against, where it comes from, and the units in use
// and waiting.
func limitLines(st *State) []string {
	var design map[string]int
	if st.Run.Design != nil {
		design = st.Run.Design.Limits
	}
	keys := map[string]bool{}
	for k := range maps.Keys(design) {
		keys[k] = true
	}
	for k := range maps.Keys(st.Run.Limits) {
		keys[k] = true
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		limit, source := design[k], "from the file"
		live, counted := st.Run.Limits[k]
		if counted && live.Max != limit {
			limit, source = live.Max, "from --limit"
		}
		capText := "no cap"
		if limit > 0 {
			capText = fmt.Sprintf("cap %d (%s)", limit, source)
		}
		waiting := 0
		if live.Waiting != nil {
			waiting = *live.Waiting
		}
		out = append(out, fmt.Sprintf("  %s: %s · %d in use · %d waiting", k, capText, live.InUse, waiting))
	}
	return out
}
