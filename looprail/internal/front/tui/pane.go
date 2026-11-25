package tui

import (
	"cmp"
	"fmt"
	"slices"
	"time"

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
	// PlaceSteps is the left column of the Steps view, and its whole width
	// while no PlaceDetail pane is open.
	PlaceSteps
	// PlaceDetail is the right column of the Steps view.
	PlaceDetail
	// PlaceView is a view of its own, named on the tab line by its Title.
	PlaceView
	// PlaceDock is the box of what the run asks, above the footer.
	PlaceDock
)

// State is what every pane reads: the run as its events tell it, and what
// the screen knows beside it. A pane changes it only through Open and
// Select.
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
	// Focus is the name of the pane the keys go to. Opened is the step a
	// person opened, and Selected the step of the row the steps select, as
	// their paths.
	Focus    string
	Opened   string
	Selected string
	// Asking is the id of the request the box shows.
	Asking string
	// Reply appends a reply to the run's replies, nil before attach began.
	// It returns attach.ErrNoReplies for a run no runner holds.
	Reply func(reply []byte) error
}

// Open opens the step at path for the panes that show one: the program
// hands each an OpenMsg once the pane that opened it is done.
func (st *State) Open(path string) { st.Opened = path }

// Select says the steps select a row of the step at path.
func (st *State) Select(path string) { st.Selected = path }

// Pane is one element of the screen. Update takes every message but the
// keys, which the program's action table hands to the pane's own methods;
// View draws the pane in a box of width by height, which the program cuts
// it to.
type Pane interface {
	Update(msg tea.Msg, st *State) tea.Cmd
	View(st *State, width, height int) string
}

// PaneDef is how a pane registers: its name, its place in the layout and
// its order there, the title of the view it is, what it opens for, and how
// to make one.
type PaneDef struct {
	Name  string
	Place Place
	Order int
	// Title names a PlaceView pane on the tab line.
	Title string
	// Opens says the pane is drawn; nil draws it always. A view that is not
	// open is left off the tab line.
	Opens func(st *State) bool
	New   func() Pane
}

func (d PaneDef) open(st *State) bool { return d.Opens == nil || d.Opens(st) }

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
