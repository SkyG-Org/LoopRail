package tui

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// PaneNames are the panes of the screen, one for each group of the web
// page's elements. A pane registers under one of them.
var PaneNames = []string{"status", "steps", "detail", "requests", "failure", "trail", "operator", "setup", "controls"}

// Place is where a pane sits in the layout.
type Place int

const (
	// PlaceHeader is the lines across the top.
	PlaceHeader Place = iota
	// PlaceMain is the left column, and the whole width when no side pane
	// is open.
	PlaceMain
	// PlaceSide is the right column, its panes stacked.
	PlaceSide
	// PlaceFooter is the lines across the bottom, above the help line.
	PlaceFooter
)

// State is what every pane reads: the run as its events tell it, and what
// the screen knows beside it. A pane changes it only through Open.
type State struct {
	// Run is a copy of the model, which the next change replaces whole;
	// Change is what that change was.
	Run    *runmodel.Run
	Change runmodel.Change
	// Reader reads what the events point to, nil before attach began.
	Reader  *content.Reader
	Version string
	Now     time.Time
	// Over says every event is read and no runner runs the run any more.
	Over bool
	// Focus is the name of the pane the keys go to, and Opened the step a
	// person opened, as its path.
	Focus  string
	Opened string
	// Reply appends a reply to the run's replies, nil before attach began.
	// It returns attach.ErrNoReplies for a run no runner holds.
	Reply func(reply []byte) error
	// Grabbed is the pane that takes every key, whichever pane has the
	// focus, until it lets go: a pane that asks for a confirm.
	Grabbed string
}

// Open opens the step at path for the panes that show one: the program
// hands each an OpenMsg once the pane that opened it is done.
func (st *State) Open(path string) { st.Opened = path }

// Grab has the pane name take every key, the program's own included, until
// Release.
func (st *State) Grab(name string) { st.Grabbed = name }

// Release returns the keys to the focused pane.
func (st *State) Release() { st.Grabbed = "" }

// Pane is one element of the screen. Update takes every message but the
// keys, which only the focused pane gets; View draws the pane in a box of
// width by height, which the program cuts it to.
type Pane interface {
	Update(msg tea.Msg, st *State) tea.Cmd
	View(st *State, width, height int) string
}

// PaneDef is how a pane registers: its name, its place in the layout and
// its order there, the keys it takes when focused, what it opens for, and
// how to make one.
type PaneDef struct {
	Name  string
	Place Place
	Order int
	Keys  []key.Binding
	// Always are keys the pane takes while it is open, whichever pane has
	// the focus. They do not make it focusable, and the help line lists
	// them while it is open.
	Always []key.Binding
	// Opens says the pane is drawn; nil draws it always.
	Opens func(st *State) bool
	New   func() Pane
}

func (d PaneDef) open(st *State) bool { return d.Opens == nil || d.Opens(st) }

// focusable says the pane takes keys.
func (d PaneDef) focusable() bool { return len(d.Keys) > 0 }

// Registry holds the panes a program draws.
type Registry struct {
	names []string
	defs  []PaneDef
}

// NewRegistry is a registry of the panes named names.
func NewRegistry(names ...string) *Registry {
	return &Registry{names: names}
}

// panes is the registry each pane's file adds itself to.
var panes = NewRegistry(PaneNames...)

// Register adds d. It panics on a name the registry does not name, or one
// already added, since each is a mistake in a pane's own file.
func (r *Registry) Register(d PaneDef) {
	if !slices.Contains(r.names, d.Name) {
		panic(fmt.Sprintf("tui: no pane is named %q; the names are %v", d.Name, r.names))
	}
	if slices.ContainsFunc(r.defs, func(o PaneDef) bool { return o.Name == d.Name }) {
		panic(fmt.Sprintf("tui: pane %q registered twice", d.Name))
	}
	if d.New == nil {
		panic(fmt.Sprintf("tui: pane %q has no New", d.Name))
	}
	r.defs = append(r.defs, d)
	slices.SortStableFunc(r.defs, func(a, b PaneDef) int {
		return cmp.Or(cmp.Compare(a.Place, b.Place), cmp.Compare(a.Order, b.Order))
	})
}

// Defs are the registered panes in the order the layout draws them.
func (r *Registry) Defs() []PaneDef { return slices.Clone(r.defs) }
