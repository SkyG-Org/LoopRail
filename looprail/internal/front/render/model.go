package render

import (
	"fmt"
	"html/template"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// overviewID is the one file's overview. A folder's looprails are named by
// their files instead.
const overviewID = "overview"

// indexID is a folder's list of looprails. The other ids are the page's
// own, which no looprail or step may take.
const indexID = "index"

// setupMode is the mode of the address that opens a view's Setup, and
// stateMode the one that opens its State view.
const (
	setupMode = "setup"
	stateMode = "state"
)

var pageIDs = append([]string{indexID, overviewID, "prev", "next", "counter", "picker", "arrow", "arrow-fail", "arrow-hot"}, iconIDs()...)

// inputsKind is the kind of the node that holds a looprail's inputs, which
// is not a step.
const inputsKind = "inputs"

// forEachIcon is the symbol that marks a step that runs once per item.
const forEachIcon = "foreach"

// iconID is the sprite symbol of a step kind's icon, which the page draws
// beside the kind's name.
func iconID(kind string) string { return "icon-" + kind }

func iconIDs() []string {
	ids := []string{iconID(inputsKind), iconID(forEachIcon)}
	for _, k := range spec.Kinds {
		ids = append(ids, iconID(k))
	}
	return ids
}

func iconOfClass(class string) string { return iconID(strings.TrimPrefix(class, "k-")) }

func (c *card) Icon() string      { return iconOfClass(c.Class) }
func (k *kindCount) Icon() string { return iconOfClass(k.Class) }

type doc struct {
	Version string
	// UpdateURL is the newer release the live page links "update
	// available" to. A static page never has one, so it stays the same.
	UpdateURL string
	// SimpleURL is the Simple page the header's switch links to, when run
	// --web serves the live page beside it, which then draws the Ask
	// Operator control, the inputs and the status bar from the Simple
	// page's changes. Any other page has none, and no switch.
	SimpleURL string
	CSS       template.CSS
	JS        template.JS
	Title     string
	Folder    *folder
	Views     []*view
	// Live is set on the page looprail run --web serves, which adds LiveCSS
	// and LiveJS to follow the run and answer what it asks.
	Live    bool
	LiveCSS template.CSS
	LiveJS  template.JS
	// ThemeJS applies a page's saved theme before it paints.
	ThemeJS template.JS
	// StateCSS and StateJS draw the [state] of the looprails a page
	// looprail render wrote shows, as the live page draws a run's. They are
	// set only when one of its looprails, or one they run, declares state.
	StateCSS template.CSS
	StateJS  template.JS
}

type folder struct {
	Path    string
	Entries []*entry
	Loaded  int
}

type entry struct {
	Path   string
	View   *view
	Errors string
}

type view struct {
	ID      string
	Root    *looprailInfo
	Flow    *flow
	Kinds   []*kindCount
	Total   int
	Outline []*item
	Cards   []*card
	FirstID string
	RunBy   []runBy
	Setup   *setup
	// State is the state part of the looprail's design event, nil when
	// neither it nor a looprail it runs declares state.
	State *stateData
}

type runBy struct {
	Looprail link
	Block    link
}

type looprailInfo struct {
	ID          string
	Name        string
	Description string
	Path        string
	Inputs      []*input
	Derived     []*input
	Limits      []pair
}

type input struct {
	// Key names the input on the whole page, as w1.tag, so a box can say
	// which inputs it reads.
	Key  string
	Name string
	// Type is the input's type in a line, and its default as render.Value
	// draws it.
	Type        template.HTML
	Required    bool
	Description string
	// Source says, for a looprail step's looprail, where the block takes the
	// input from, and SourceID links to it when it is an input of the
	// looprail the block sits in.
	Source   string
	SourceID string
}

type pair struct{ Name, Value string }

type kindCount struct {
	Kind, Class string
	N           int
}

type item struct {
	*card
	Kids []*item
}

type card struct {
	ID          string
	Name        string
	Kind        string
	Class       string
	Description string
	Crumbs      []link
	Reads       []*read
	Env         []string
	Writes      []*write
	Flow        []*row
	Config      []*row
	Run         *runInfo
	// Params is what an inputs node shows: the inputs, derived inputs and
	// limits of its looprail.
	Params *looprailInfo
	// ForEach is the expression a step runs once per item of, when it does.
	ForEach string
	Brief   *brief
	// Text is what the outline filter searches.
	Text string
	// Keys are the inputs the step reads, a derived one's static inputs
	// and, in a looprail step's looprail, the inputs of the looprails above
	// that the block passes on.
	Keys []string
	// StatePath is the step's name as the design event names it, as
	// docs/stale, set only in a view whose looprail keeps state.
	StatePath string
	step      *spec.Step
	// file is the looprail the step is in, and where its path within the
	// looprail shown, as docs/stale.
	file  *spec.File
	where string
}

// brief is a step's brief file and its text as written, its references
// shown, not resolved.
type brief struct {
	Path string
	Text string
}

type read struct {
	Ref         string
	Type        template.HTML
	Description string
	ID          string
}

type write struct {
	Name        string
	Type        template.HTML
	Description string
	UsedBy      []link
}

type runInfo struct {
	Looprail *looprailInfo
	FirstID  string
	Steps    int
	ForEach  string
	// ViewID is the view of the looprail, when it is a file of the folder
	// rendered.
	ViewID string
}

type scope struct {
	file     *spec.File
	info     *looprailInfo
	cards    map[string]*card
	static   map[string]*input
	derived  map[string]*derivedInput
	inputsID string
}

type derivedInput struct {
	*input
	Keys []string
}

type builder struct {
	looprails int
	ids       map[string]bool
	// views finds the view of a looprail by its file's absolute path, and
	// base is what a looprail step's path is relative to.
	views map[string]string
	base  string
	// paths is each looprail's path as the page shows it.
	paths map[*spec.File]string
}

type unit struct {
	Info  *looprailInfo
	Flow  *flow
	Items []*item
	// cards holds the looprail's cards and those of the looprails it runs.
	cards []*card
}

func newBuilder(base string) *builder {
	b := &builder{ids: map[string]bool{}, views: map[string]string{}, base: base, paths: map[*spec.File]string{}}
	for _, id := range pageIDs {
		b.ids[id] = true
	}
	return b
}

func newDoc(f *spec.File) *doc {
	b := newBuilder(".")
	out := pageDoc(f.Name)
	out.Views = []*view{b.view(f, overviewID, "step-", stateOf(f, b.base))}
	return out
}

func pageDoc(title string) *doc {
	return &doc{CSS: template.CSS(pageAssets.CSS), JS: template.JS(pageAssets.JS), ThemeJS: template.JS(pageAssets.ThemeJS), Title: title}
}

// liveTitle is the live page's title until the run's design names its
// looprail.
const liveTitle = "run"

func newLiveDoc() *doc {
	out := pageDoc(liveTitle)
	out.Live = true
	out.LiveCSS, out.LiveJS = template.CSS(pageAssets.LiveCSS), template.JS(pageAssets.LiveJS)
	return out
}

// Entry is one file of a folder to render: the looprail, loaded with its
// looprail steps, or the errors that stopped it loading.
type Entry struct {
	Path   string
	File   *spec.File
	Errors string
}

func newFolderDoc(path, base string, entries []Entry) *doc {
	b := newBuilder(base)
	ids := make([]string, len(entries))
	states := make([]*stateData, len(entries))
	for i, e := range entries {
		if e.File == nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(e.Path), filepath.Ext(e.Path))
		ids[i] = b.id(slug(name, "looprail"))
		// The address names a view's Setup as <view>~setup, and the State
		// view of one that keeps state as <view>~state, which no step of
		// it may take.
		b.ids[ids[i]+"~"+setupMode] = true
		if states[i] = stateOf(e.File, base); states[i] != nil {
			b.ids[ids[i]+"~"+stateMode] = true
		}
		if abs, err := filepath.Abs(e.Path); err == nil {
			b.views[abs] = ids[i]
		}
	}
	d := pageDoc(path)
	d.Folder = &folder{Path: path}
	byID := map[string]*view{}
	for i, e := range entries {
		en := &entry{Path: e.Path, Errors: e.Errors}
		if e.File != nil {
			en.View = b.view(e.File, ids[i], ids[i]+"~", states[i])
			d.Views = append(d.Views, en.View)
			byID[en.View.ID] = en.View
			d.Folder.Loaded++
		}
		d.Folder.Entries = append(d.Folder.Entries, en)
	}
	for _, v := range d.Views {
		for _, it := range v.Outline {
			if it.Run == nil || byID[it.Run.ViewID] == nil {
				continue
			}
			to := byID[it.Run.ViewID]
			to.RunBy = append(to.RunBy, runBy{Looprail: link{ID: v.ID, Name: v.Root.Name}, Block: link{ID: it.ID, Name: it.Name}})
		}
	}
	return d
}

// view draws f as the view id, its steps' ids starting with stepPrefix,
// and st the state part of its design, nil when it keeps none.
func (b *builder) view(f *spec.File, id, stepPrefix string, st *stateData) *view {
	u := b.looprail(f, stepPrefix, "", []link{{ID: id, Name: f.Name}})
	v := &view{ID: id, Root: u.Info, Flow: u.Flow, Outline: u.Items, Setup: b.setupOf(f, u), State: st}
	v.number(u.Items)
	if v.State != nil {
		for _, c := range v.Cards {
			if c.Kind != inputsKind {
				c.StatePath = c.where
			}
		}
	}
	for _, c := range v.Cards {
		if c.Kind == inputsKind {
			continue
		}
		v.Total++
		i := slices.IndexFunc(v.Kinds, func(k *kindCount) bool { return k.Kind == c.Kind })
		if i < 0 {
			v.Kinds = append(v.Kinds, &kindCount{Kind: c.Kind, Class: c.Class})
			i = len(v.Kinds) - 1
		}
		v.Kinds[i].N++
	}
	if i := slices.IndexFunc(v.Cards, func(c *card) bool { return c.Kind != inputsKind }); i >= 0 {
		v.FirstID = v.Cards[i].ID
	}
	return v
}

func (v *view) number(items []*item) {
	for _, it := range items {
		v.Cards = append(v.Cards, it.card)
		v.number(it.Kids)
	}
}

func slug(text, empty string) string {
	s := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '_'
	}, text)
	if s == "" {
		return empty
	}
	return s
}

// id makes base unique on the page. A step's base reads as its path, as
// step-code.review, so a link to it says which step it is and survives a
// new render.
func (b *builder) id(base string) string {
	id := base
	for n := 2; b.ids[id]; n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	b.ids[id] = true
	return id
}

func (b *builder) looprail(f *spec.File, prefix, path string, crumbs []link) *unit {
	b.looprails++
	sc := newScope(f, "w"+strconv.Itoa(b.looprails), crumbs)
	b.paths[f] = sc.info.Path
	u := &unit{Info: sc.info}
	cards := b.cards(f, prefix, path, crumbs, sc)
	u.cards = slices.Clone(cards)
	children := make([]*unit, len(f.Steps))
	for i, s := range f.Steps {
		if s.Child == nil {
			continue
		}
		next := append(slices.Clone(crumbs), link{ID: cards[i].ID, Name: s.Name + " (" + s.Child.Name + ")"})
		children[i] = b.looprail(s.Child, prefix+slug(s.Name, "_")+".", path+s.Name+"/", next)
		cards[i].Run = b.runBlock(s, children[i], sc)
		u.cards = append(u.cards, children[i].cards...)
	}
	sc.wire(cards, children)
	u.Flow, u.Items = picture(f, b.inputsCard(sc, crumbs, prefix), cards, children)
	return u
}

func (b *builder) cards(f *spec.File, prefix, path string, crumbs []link, sc *scope) []*card {
	cards := make([]*card, len(f.Steps))
	for i, s := range f.Steps {
		cards[i] = &card{
			ID: b.id(prefix + slug(s.Name, "_")), Name: s.Name, Kind: s.Kind, Class: "k-" + s.Kind,
			Description: s.Description, Crumbs: crumbs, step: s, ForEach: s.ForEach, file: f, where: path + s.Name,
		}
		if s.Brief != "" {
			text := s.BriefText
			if strings.TrimSpace(text) == "" {
				text = ""
			}
			cards[i].Brief = &brief{Path: s.Brief, Text: text}
		}
		sc.cards[s.Name] = cards[i]
	}
	return cards
}

// wire fills in what each card reads and writes, and how it is joined to
// the other steps, once every card of the looprail and of the looprails it
// runs exists.
func (sc *scope) wire(cards []*card, children []*unit) {
	for _, cd := range cards {
		cd.writes()
	}
	for _, cd := range cards {
		sc.reads(cd)
	}
	for i, cd := range cards {
		if children[i] != nil {
			sc.alias(cd.step, children[i])
		}
	}
	then := reverseNeeds(sc.file.Steps)
	ids := make(map[string]string, len(cards))
	for _, cd := range cards {
		ids[cd.Name] = cd.ID
	}
	for _, cd := range cards {
		cd.Flow = flowRows(cd.step, then[cd.Name], ids)
		cd.Config = configRows(cd.step)
		cd.Text = strings.ToLower(cd.Name + " " + cd.Description)
	}
}

// inputsCard is the card of the node that shows a looprail's inputs, or nil
// when it takes none and has no derived inputs or limits.
func (b *builder) inputsCard(sc *scope, crumbs []link, prefix string) *card {
	info := sc.info
	if len(info.Inputs)+len(info.Derived)+len(info.Limits) == 0 {
		return nil
	}
	return &card{
		ID: b.id(prefix + inputsKind), Name: inputsKind, Kind: inputsKind, Class: "k-" + inputsKind,
		Description: "What " + info.Name + " takes in.", Crumbs: crumbs, Params: info,
		Text: "inputs derived limits " + strings.ToLower(info.Name),
	}
}

// withInputs puts the inputs node before the steps, as a step every step
// that needs nothing needs, so the inputs flow into the first steps.
func withInputs(steps []*spec.Step) []*spec.Step {
	name := "\x00" + inputsKind
	out := []*spec.Step{{Name: name}}
	for _, s := range steps {
		if len(s.Needs) == 0 {
			first := *s
			first.Needs = []string{name}
			s = &first
		}
		out = append(out, s)
	}
	return out
}

func picture(f *spec.File, inputs *card, cards []*card, children []*unit) (*flow, []*item) {
	steps := f.Steps
	nodes := make([]*gnode, 0, len(cards)+1)
	owner := make(map[*gnode]int, len(cards)+1)
	if inputs != nil {
		steps = withInputs(f.Steps)
		n := &gnode{card: inputs}
		nodes = append(nodes, n)
		owner[n] = -1
	}
	for i, cd := range cards {
		n := &gnode{card: cd, Note: marks(cd.step)}
		if children[i] != nil {
			n.Flow = children[i].Flow
		}
		nodes = append(nodes, n)
		owner[n] = i
	}
	fl := layout(steps, nodes)
	var items []*item
	for _, n := range inOrder(nodes) {
		it := &item{card: n.card}
		if i := owner[n]; i >= 0 && children[i] != nil {
			it.Kids = children[i].Items
		}
		items = append(items, it)
	}
	return fl, items
}

func newScope(f *spec.File, id string, crumbs []link) *scope {
	sc := &scope{
		file:     f,
		info:     &looprailInfo{ID: id, Name: f.Name, Description: f.Description, Path: f.Path},
		cards:    map[string]*card{},
		static:   map[string]*input{},
		derived:  map[string]*derivedInput{},
		inputsID: crumbs[len(crumbs)-1].ID,
	}
	for _, in := range f.Static {
		sc.static[in.Name] = &input{
			Key: id + "." + in.Name, Name: in.Name, Type: typeOf(in.Declaration),
			Required: in.Default == nil, Description: in.Description,
		}
		sc.info.Inputs = append(sc.info.Inputs, sc.static[in.Name])
	}
	for _, d := range f.Derived {
		in := &input{
			Key: id + "." + d.Name, Name: d.Name, Type: "string, derived", Source: d.Value,
			Description: "Worked out from the static inputs before any step runs.",
		}
		di := &derivedInput{input: in, Keys: []string{in.Key}}
		for _, r := range d.T.Refs() {
			if len(r.Parts) == 2 && r.Parts[0] == "inputs" && sc.static[r.Parts[1]] != nil {
				di.Keys = append(di.Keys, sc.static[r.Parts[1]].Key)
			}
		}
		sc.derived[d.Name] = di
		sc.info.Derived = append(sc.info.Derived, in)
	}
	for _, k := range slices.Sorted(maps.Keys(f.Limits)) {
		sc.info.Limits = append(sc.info.Limits, pair{Name: k, Value: strconv.Itoa(f.Limits[k])})
	}
	return sc
}

func (b *builder) runBlock(s *spec.Step, child *unit, parent *scope) *runInfo {
	passed := make([]*input, len(child.Info.Inputs))
	for i, in := range child.Info.Inputs {
		c := *in
		c.Source, c.SourceID = passedFrom(&c, s, parent)
		passed[i] = &c
	}
	r := &runInfo{
		Looprail: &looprailInfo{ID: child.Info.ID, Name: child.Info.Name, Path: s.Looprail, Inputs: passed},
		Steps:    len(child.Items), ForEach: s.ForEach,
	}
	if len(child.Items) > 0 {
		r.FirstID = child.Items[0].ID
	}
	path := s.Looprail
	if !filepath.IsAbs(path) {
		path = filepath.Join(b.base, path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		r.ViewID = b.views[abs]
	}
	return r
}

// passedFrom says where a looprail step takes one of its looprail's inputs, as
// the engine's childInputs does, and links to the input it is taken from.
func passedFrom(in *input, s *spec.Step, parent *scope) (string, string) {
	if s.ForEach != "" {
		return forEachSource(in), ""
	}
	switch {
	case slices.Contains(s.PassedInputs(parent.file), in.Name):
		return "the input " + in.Name + " of " + parent.info.Name, parent.inputsID
	case !in.Required:
		return "Nothing passes it, so it takes its default.", ""
	}
	return "Nothing passes it, and it is required.", ""
}

func forEachSource(in *input) string {
	if in.Name == "item" {
		text := "An item that is not an object is passed as it is, and an object passes its field item."
		if in.Required {
			return text + " An object without the field fails its run, because the input is required."
		}
		return text + " An object without the field leaves it at its default."
	}
	text := "Taken from the field " + in.Name + " of each item that is an object holding it."
	if in.Required {
		return text + " Any other item fails its run, because the input is required."
	}
	return text + " Any other item leaves it at its default."
}

// alias marks the steps of a looprail step's looprail that read an input the
// block passes on as reading the parent's input too, and every static input
// a derived one is made from, so highlighting any of them finds the steps.
// A nested block has already done the same for the looprails below it.
func (sc *scope) alias(s *spec.Step, child *unit) {
	for _, name := range s.PassedInputs(sc.file) {
		from := child.Info.ID + "." + name
		for _, c := range child.cards {
			if !slices.Contains(c.Keys, from) {
				continue
			}
			for _, k := range sc.keys(name) {
				if !slices.Contains(c.Keys, k) {
					c.Keys = append(c.Keys, k)
				}
			}
			slices.Sort(c.Keys)
		}
	}
}

func (sc *scope) keys(name string) []string {
	if in := sc.static[name]; in != nil {
		return []string{in.Key}
	}
	return sc.derived[name].Keys
}

func reverseNeeds(steps []*spec.Step) map[string][]string {
	then := map[string][]string{}
	for _, s := range steps {
		for _, up := range s.Needs {
			then[up] = append(then[up], s.Name)
		}
	}
	return then
}

// writes lists every output the step has, the ones its kind gives it
// included, since those are what another step may reference.
func (c *card) writes() {
	for _, name := range slices.Sorted(maps.Keys(c.step.Out)) {
		d := c.step.Out[name]
		desc := d.Description
		if desc == "" {
			desc = builtinOutput(c.step, name)
		}
		c.Writes = append(c.Writes, &write{Name: name, Type: typeOf(*d), Description: desc})
	}
}

func builtinOutput(s *spec.Step, name string) string {
	switch {
	case s.Kind == spec.KindAPI && name == "status_code":
		return "The HTTP status of the response."
	case s.Kind == spec.KindAPI && name == "body":
		return "The body of the response, as text."
	case s.Kind == spec.KindMCP && name == "text":
		return "The text content of the tool's result."
	case s.Kind == spec.KindHuman:
		return humanOutput(s.Input, name)
	case s.Kind == spec.KindAgentGate && name == "verdict":
		return "What the gate decided."
	}
	if q := s.Questions[name]; q != nil {
		return q.Instructions
	}
	if q, ok := strings.CutSuffix(name, spec.ConfidenceSuffix); ok && s.Questions[q] != nil {
		return "How sure the decision model is of " + q + ", from 0 to 1."
	}
	if q, ok := strings.CutSuffix(name, spec.ProbabilitiesSuffix); ok && s.Questions[q] != nil {
		return "How likely the decision model finds each answer to " + q + "."
	}
	return ""
}

// humanOutput says what the output name of a human step with input in
// holds: answer, a value of the input's kind, and for a form one output per
// field besides, which says what the field's schema says.
func humanOutput(in *spec.HumanInput, name string) string {
	kind := ""
	if in != nil {
		kind = in.Kind
	}
	switch {
	case name == "answer" && kind == spec.InputConfirm:
		return "Whether the person answered yes."
	case name == "answer" && kind == spec.InputChoice:
		return "The option the person picked, as its list gives it."
	case name == "answer" && kind == spec.InputMultiChoice:
		return "The options the person picked, as their list gives them, in its order."
	case name == "answer" && kind == spec.InputForm:
		return "The form the person filled in, an object of its fields."
	case name == "answer":
		return "What the person answered."
	case kind != spec.InputForm:
		return ""
	}
	props, _ := in.Schema["properties"].(map[string]any)
	field, _ := props[name].(map[string]any)
	for _, k := range []string{"description", "title"} {
		if s, ok := field[k].(string); ok && s != "" {
			return s
		}
	}
	return "The form's field " + name + ", as the person filled it in."
}

func (c *card) write(name string) *write {
	for _, w := range c.Writes {
		if w.Name == name {
			return w
		}
	}
	return nil
}

func (w *write) usedBy(c *card) {
	l := link{ID: c.ID, Name: c.Name}
	if !slices.Contains(w.UsedBy, l) {
		w.UsedBy = append(w.UsedBy, l)
	}
}

// statusFields are the fields of a step a reference reads besides its outputs,
// each with its JSON Schema and what it says.
var statusFields = map[string]struct {
	schema map[string]any
	what   string
}{
	"status":   {map[string]any{"enum": []any{"passed", "failed", "skipped"}}, "How the step ended: passed, failed or skipped."},
	"loops":    {map[string]any{"type": "integer"}, "How many times an on_fail edge sent the run back to the step."},
	"accepted": {map[string]any{"type": "boolean"}, "Whether the gate accepted."},
}

// typeOf is the type the page shows for a declaration: its schema in a line,
// and its default, as Value draws it.
func typeOf(d spec.Declaration) template.HTML {
	line := template.HTML(template.HTMLEscapeString(d.Schema.Describe()))
	if d.Default != nil {
		line += ", default " + Value(d.Default, ValueOpts{Label: "the default"})
	}
	return line
}

// describe is the line a schema table shows as.
func describe(table map[string]any) template.HTML {
	s, _ := schema.Parse(table)
	return template.HTML(template.HTMLEscapeString(s.Describe()))
}

// reads counts a looprail step as reading the inputs it passes on, since its
// looprail's steps read them.
func (sc *scope) reads(c *card) {
	refs := c.step.Refs()
	for _, name := range c.step.PassedInputs(sc.file) {
		refs = append(refs, tmpl.Ref{Parts: []string{"inputs", name}})
	}
	slices.SortStableFunc(refs, func(a, b tmpl.Ref) int { return strings.Compare(a.String(), b.String()) })
	seen := map[string]bool{}
	keys := map[string]bool{}
	for _, r := range refs {
		ref := r.String()
		if seen[ref] {
			continue
		}
		seen[ref] = true
		switch r.Parts[0] {
		case "inputs":
			sc.inputRead(c, r, keys)
		case "steps":
			sc.stepRead(c, r)
		}
	}
	c.Env = c.step.EnvRefs
	c.Keys = slices.Sorted(maps.Keys(keys))
}

func (sc *scope) inputRead(c *card, r tmpl.Ref, keys map[string]bool) {
	if len(r.Parts) != 2 {
		return
	}
	name := r.Parts[1]
	switch {
	case sc.static[name] != nil:
		in := sc.static[name]
		keys[in.Key] = true
		c.Reads = append(c.Reads, &read{Ref: r.String(), Type: in.Type, Description: in.Description, ID: sc.inputsID})
	case sc.derived[name] != nil:
		d := sc.derived[name]
		for _, k := range d.Keys {
			keys[k] = true
		}
		c.Reads = append(c.Reads, &read{Ref: r.String(), Type: d.Type, Description: "Worked out as " + d.Source + ".", ID: sc.inputsID})
	}
}

func (sc *scope) stepRead(c *card, r tmpl.Ref) {
	p := r.Parts
	if len(p) < 3 {
		return
	}
	from := sc.cards[p[1]]
	if from == nil {
		return
	}
	rd := &read{Ref: r.String(), ID: from.ID}
	switch {
	case p[2] != "outputs":
		f, ok := statusFields[p[2]]
		if !ok {
			return
		}
		rd.Type, rd.Description = describe(f.schema), f.what
	case len(p) == 3:
		rd.Type = describe(map[string]any{"type": "array"})
		rd.Description = fmt.Sprintf("What %s produced for each of its items.", p[1])
		for _, w := range from.Writes {
			w.usedBy(c)
		}
	default:
		w := from.write(p[3])
		if w == nil {
			return
		}
		rd.Type, rd.Description = w.Type, w.Description
		w.usedBy(c)
	}
	c.Reads = append(c.Reads, rd)
}

// marks is what a box shows under its kind: the looprail a looprail step runs,
// and the fields that change when or how often the step runs.
func marks(s *spec.Step) string {
	var out []string
	if s.Child != nil {
		out = append(out, "runs "+s.Child.Name)
	}
	if s.When != "" {
		out = append(out, "when")
	}
	if s.ForEach != "" {
		out = append(out, "for_each")
	}
	if s.MaxLoops != nil {
		out = append(out, fmt.Sprintf("max_loops %d", *s.MaxLoops))
	}
	if s.Failover != "" {
		out = append(out, "failover "+s.Failover)
	}
	return strings.Join(out, ", ")
}
