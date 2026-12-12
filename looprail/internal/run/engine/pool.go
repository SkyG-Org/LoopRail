package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Session is a live harness session of a named agent, ACP or HTTP, that the
// pool keeps between the steps that share it.
type Session interface {
	Close() error
	// Exited reports that the harness behind the session is gone.
	Exited() bool
}

// Talker is a Session a person can talk to about a failure: Talk prompts it
// with text, reporting what it does to t, and returns its reply.
type Talker interface {
	Talk(ctx context.Context, t *Task, text string) (string, error)
}

// SessionSpec is what a session was started with. A step whose spec differs
// from the live session's gets a new session.
type SessionSpec struct {
	Cwd string
	Env map[string]string
	// Tmpdirs maps each temp folder variable to its path. A step may see
	// names the session lacks, as a child looprail's own folders, and still
	// use it, but every name the session has must keep its path.
	Tmpdirs map[string]string
	// MCP names the MCP servers the session was given.
	MCP []string
}

func (s SessionSpec) differs(o SessionSpec) string {
	var what []string
	if s.Cwd != o.Cwd {
		what = append(what, "cwd")
	}
	if !maps.Equal(s.Env, o.Env) {
		what = append(what, "env")
	}
	for name, path := range s.Tmpdirs {
		if got, ok := o.Tmpdirs[name]; !ok || got != path {
			what = append(what, "tmpdirs")
			break
		}
	}
	if !slices.Equal(sorted(s.MCP), sorted(o.MCP)) {
		what = append(what, "MCP servers")
	}
	return strings.Join(what, ", ")
}

// unseen is the temp folder variables of o that the session s lacks.
func (s SessionSpec) unseen(o SessionSpec) []string {
	var names []string
	for name := range o.Tmpdirs {
		if _, ok := s.Tmpdirs[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// Place is one looprail step above a nested run, with its item when it runs
// once per for_each item.
type Place struct {
	Step string
	Item *int
}

// SessionKey names the session a step of a named agent uses. A key ignores
// loops and retries, so on_fail sending the run back to a step finds the same
// session. Under "step" it is the step and its item, nested looprail steps
// included; under "item" the for_each items above and of the step; under
// "run" the agent alone.
func SessionKey(lifetime, agent string, within []Place, step string, item *int) string {
	parts := []string{lifetime, url.PathEscape(agent)}
	switch lifetime {
	case spec.LifetimeRun:
	case spec.LifetimeItem:
		for _, p := range within {
			if p.Item != nil {
				parts = append(parts, placeName(p))
			}
		}
		if item != nil {
			parts = append(parts, "["+strconv.Itoa(*item)+"]")
		}
	default:
		for _, p := range within {
			parts = append(parts, placeName(p))
		}
		parts = append(parts, placeName(Place{Step: step, Item: item}))
	}
	return strings.Join(parts, "/")
}

func placeName(p Place) string {
	name := url.PathEscape(p.Step)
	if p.Item != nil {
		name += "[" + strconv.Itoa(*p.Item) + "]"
	}
	return name
}

// Pool holds the live sessions of a run's named agents, shared with the
// looprails the run runs. One unit at a time uses a key, and holds its slots
// only while it runs: a session idle between steps holds none, so paused
// sessions cannot starve the steps that would let them end. A person's talk
// with a session about a failure holds the key and the step's slots too.
// The checkpoint keeps no session, but a store given with Persist keeps the
// id of each "run" and "item" session, so a continued run can load it again.
type Pool struct {
	mu      sync.Mutex
	agents  map[string]*spec.NamedAgent
	entries map[string]*entry
	locks   map[string]chan struct{}
	waiting map[string]int
	// killed is set once a person killed the run, so every session closed
	// from then on ends at once.
	killed atomic.Bool
	// Exhausted holds the llm rows a usage limit exhausted, for every named
	// agent of the run and of the looprails it runs.
	Exhausted *Exhaustion
	// store keeps records, by key, as they change. earlier holds the
	// records of the run before, which a key takes once, and continued is
	// set for a run that continues one.
	store     SessionStore
	records   map[string]SessionRecord
	earlier   map[string]SessionRecord
	continued bool
	// saving orders the store's saves.
	saving sync.Mutex
}

// SessionRecord is a "run" or "item" session the run folder keeps: its
// agent, its ACP id, the llm row it ran on with that row's provider and
// model, and the directory it opened in.
type SessionRecord struct {
	Agent    string `json:"agent"`
	ID       string `json:"id"`
	Row      int    `json:"row"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Cwd      string `json:"cwd"`
}

// SessionStore keeps a run's session records, by key, each time one
// changes.
type SessionStore interface {
	Save(map[string]SessionRecord) error
}

// Recorder is a Session that can say what a SessionRecord keeps of it, and
// false when it cannot.
type Recorder interface {
	Record() (SessionRecord, bool)
}

// Persist has the pool keep its "run" and "item" sessions in store. A run
// that continues another passes continued, with the records of the run
// before it as earlier, which a step may load in place of a new session.
func (p *Pool) Persist(store SessionStore, earlier map[string]SessionRecord, continued bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.store, p.earlier, p.continued = store, maps.Clone(earlier), continued
	p.records = maps.Clone(earlier)
	if p.records == nil {
		p.records = map[string]SessionRecord{}
	}
}

// remember keeps rec under key, or forgets key when rec is nil, and saves
// the records.
func (p *Pool) remember(key string, rec *SessionRecord) error {
	p.mu.Lock()
	if p.store == nil {
		p.mu.Unlock()
		return nil
	}
	if rec == nil {
		if _, ok := p.records[key]; !ok {
			p.mu.Unlock()
			return nil
		}
		delete(p.records, key)
	} else {
		p.records[key] = *rec
	}
	all := maps.Clone(p.records)
	p.saving.Lock()
	p.mu.Unlock()
	defer p.saving.Unlock()
	return p.store.Save(all)
}

// Exhaustion is the llm rows a usage limit exhausted for the rest of a run,
// keyed by provider, model and command, and the row each named agent was
// last limited on, keyed by AgentScope.
type Exhaustion struct {
	mu   sync.Mutex
	rows map[string]bool
	last map[string]int
}

func NewExhaustion() *Exhaustion {
	return &Exhaustion{rows: map[string]bool{}, last: map[string]int{}}
}

func rowKey(row spec.LLM) string {
	return strings.Join(append([]string{row.Provider, row.Model}, row.Command...), "\x00")
}

// AgentScope names agent within the looprail steps above its run, so the
// same-named agents of two looprails sharing a pool stay apart.
func AgentScope(agent string, within []Place) string {
	parts := []string{}
	for _, p := range within {
		parts = append(parts, placeName(p))
	}
	return strings.Join(append(parts, url.PathEscape(agent)), "/")
}

// Exhaust marks row, llm row i of the agent scope names, exhausted. A nil
// Exhaustion holds nothing.
func (x *Exhaustion) Exhaust(scope string, i int, row spec.LLM) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.rows[rowKey(row)] = true
	x.last[scope] = i
}

// Has reports whether a row with row's provider, model and command is
// exhausted.
func (x *Exhaustion) Has(row spec.LLM) bool {
	if x == nil {
		return false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.rows[rowKey(row)]
}

// Last is the llm row the agent scope names was last limited on, false
// when it was never.
func (x *Exhaustion) Last(scope string) (int, bool) {
	if x == nil {
		return 0, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	i, ok := x.last[scope]
	return i, ok
}

// Killer is a Session that can end at once, with no grace for its harness
// to exit, for a run a person killed.
type Killer interface {
	Kill() error
}

type entry struct {
	agent    string
	lifetime string
	owner    *run
	// scope is the for_each item path above a nested run, set when the run
	// iterates none of its own: the item's end, not the run's, closes it.
	scope  string
	scoped bool
	// step is the step of a "step" key, and item the for_each item of the
	// unit that made the key.
	step string
	item *int
	sess Session
	spec SessionSpec
}

func NewPool() *Pool {
	return &Pool{agents: map[string]*spec.NamedAgent{}, entries: map[string]*entry{}, locks: map[string]chan struct{}{}, waiting: map[string]int{},
		Exhausted: NewExhaustion()}
}

// Define adds a run's named agents. A name the pool already holds must keep
// its llm and lifetime.
func (p *Pool) Define(agents map[string]*spec.NamedAgent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for name, a := range agents {
		if have, ok := p.agents[name]; ok && (have.Lifetime != a.Lifetime || !reflect.DeepEqual(have.LLM, a.LLM)) {
			return fmt.Errorf("agent %q has a different llm or lifetime than the looprail that runs this one", name)
		}
	}
	for name, a := range agents {
		if p.agents[name] == nil {
			p.agents[name] = a
		}
	}
	return nil
}

// Live counts the keys whose session is live.
func (p *Pool) Live() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, e := range p.entries {
		if e.sess != nil {
			n++
		}
	}
	return n
}

func (p *Pool) lock(ctx context.Context, key string) (func(), error) {
	p.mu.Lock()
	l := p.locks[key]
	if l == nil {
		l = make(chan struct{}, 1)
		p.locks[key] = l
	}
	p.waiting[key]++
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.waiting[key]--
		p.mu.Unlock()
	}()
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *Pool) talker(key string) Talker {
	t, _ := p.live(key).(Talker)
	return t
}

// talk prompts key's live session with text, bound to t, once no unit uses
// it. Like a unit, it takes its slots only after the key.
func (p *Pool) talk(ctx context.Context, key string, t *Task, text string, slots func(context.Context) (func(), error)) (string, error) {
	unlock, err := p.lock(ctx, key)
	if err != nil {
		return "", err
	}
	defer unlock()
	s := p.talker(key)
	if s == nil {
		return "", errNoSession
	}
	release, err := slots(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	return s.Talk(ctx, t, text)
}

func (p *Pool) Waiting(key string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waiting[key]
}

func (p *Pool) hold(key string, fill func() *entry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries[key] == nil {
		p.entries[key] = fill()
	}
}

func (p *Pool) settle(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.entries[key]; e != nil && e.sess == nil {
		delete(p.entries, key)
	}
}

func (p *Pool) close(keep func(key string, e *entry) bool) error {
	p.mu.Lock()
	var done []*entry
	for key, e := range p.entries {
		if keep(key, e) {
			done = append(done, e)
			delete(p.entries, key)
		}
	}
	p.mu.Unlock()
	var errs []error
	for _, e := range done {
		if e.sess != nil {
			errs = append(errs, p.end(e.sess))
		}
	}
	return errors.Join(errs...)
}

// end closes s, or kills it once the run was killed.
func (p *Pool) end(s Session) error {
	if k, ok := s.(Killer); ok && p.killed.Load() {
		return k.Kill()
	}
	return s.Close()
}

// Kill marks the run killed and kills every session the pool holds.
func (p *Pool) Kill() error {
	p.killed.Store(true)
	return p.Close()
}

func (p *Pool) Close() error {
	return p.close(func(string, *entry) bool { return true })
}

// CloseItem closes the sessions nested runs took for the for_each item at
// path, and for the items nested in it.
func (p *Pool) CloseItem(path string) error {
	return p.close(func(_ string, e *entry) bool {
		return e.scoped && (e.scope == path || strings.HasPrefix(e.scope, path+"/"))
	})
}

// ItemPath is the path of the for_each items within names, and of item of
// step when it has one.
func ItemPath(within []Place, step string, item *int) string {
	var parts []string
	for _, p := range append(slices.Clone(within), Place{Step: step, Item: item}) {
		if p.Item != nil {
			parts = append(parts, placeName(p))
		}
	}
	return strings.Join(parts, "/")
}

func (p *Pool) live(key string) Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.entries[key]; e != nil && e.sess != nil && !e.sess.Exited() {
		return e.sess
	}
	return nil
}

// Lease is a unit's hold on the session key of its named agent, for as long
// as the unit runs.
type Lease struct {
	Agent    string
	Lifetime string
	Key      string
	pool     *Pool
	// renewed tells the step why its session was replaced, and warn of a
	// problem that does not fail it.
	renewed func(why string)
	warn    func(error)
}

// Session returns the key's live session when it was started with sessSpec,
// or nil for the runner to start one and Keep it. A live session that
// cannot serve sessSpec is closed, and the step's event says why.
func (l *Lease) Session(sessSpec SessionSpec) Session {
	l.pool.mu.Lock()
	e := l.pool.entries[l.Key]
	var old Session
	why := ""
	if e != nil && e.sess != nil {
		switch diff := e.spec.differs(sessSpec); {
		case e.sess.Exited():
			why = fmt.Sprintf("a new %s session: its harness exited", l.Agent)
		case diff != "":
			verb := "differs"
			if strings.Contains(diff, ",") || diff == "MCP servers" || diff == "tmpdirs" {
				verb = "differ"
			}
			why = fmt.Sprintf("a new %s session: the step's %s %s from the live session's", l.Agent, diff, verb)
		default:
			s := e.sess
			l.pool.mu.Unlock()
			return s
		}
		old, e.sess = e.sess, nil
	}
	l.pool.mu.Unlock()
	if old != nil {
		l.pool.end(old)
		if l.renewed != nil {
			l.renewed(why)
		}
	}
	return nil
}

// Unseen is the temp folder variables of sessSpec that the key's live
// session was not started with, so its harness does not see them.
func (l *Lease) Unseen(sessSpec SessionSpec) []string {
	l.pool.mu.Lock()
	defer l.pool.mu.Unlock()
	e := l.pool.entries[l.Key]
	if e == nil || e.sess == nil {
		return nil
	}
	return e.spec.unseen(sessSpec)
}

func (l *Lease) Keep(sessSpec SessionSpec, s Session) {
	l.pool.mu.Lock()
	e := l.pool.entries[l.Key]
	var old Session
	if e != nil {
		old, e.sess, e.spec = e.sess, s, sessSpec
	}
	l.pool.mu.Unlock()
	if old != nil && old != s {
		l.pool.end(old)
	}
	if e == nil {
		l.pool.end(s)
		return
	}
	if !l.persists() {
		return
	}
	if r, ok := s.(Recorder); ok {
		if rec, ok := r.Record(); ok {
			if err := l.pool.remember(l.Key, &rec); err != nil && l.warn != nil {
				l.warn(fmt.Errorf("keeping its %s session in the run folder: %w", l.Agent, err))
			}
		}
	}
}

// persists reports whether the run folder keeps the key's session: a "run"
// or "item" one.
func (l *Lease) persists() bool {
	return l.Lifetime == spec.LifetimeRun || l.Lifetime == spec.LifetimeItem
}

// Earlier takes, once, the record of the key's session that the run folder
// kept from the run this one continues.
func (l *Lease) Earlier() (SessionRecord, bool) {
	if !l.persists() {
		return SessionRecord{}, false
	}
	l.pool.mu.Lock()
	defer l.pool.mu.Unlock()
	rec, ok := l.pool.earlier[l.Key]
	delete(l.pool.earlier, l.Key)
	return rec, ok
}

// Continued reports whether the run continues one that stopped, whose "run"
// and "item" sessions it may load.
func (l *Lease) Continued() bool {
	l.pool.mu.Lock()
	defer l.pool.mu.Unlock()
	return l.pool.continued && l.persists()
}

// Renewed tells the step why its runner replaced the key's session, as a
// session the step cannot use is.
func (l *Lease) Renewed(why string) {
	if l.renewed != nil {
		l.renewed(why)
	}
}

// Drop closes the key's live session, for a failover to start another.
func (l *Lease) Drop() {
	l.pool.mu.Lock()
	var old Session
	if e := l.pool.entries[l.Key]; e != nil {
		old, e.sess = e.sess, nil
	}
	l.pool.mu.Unlock()
	if old != nil {
		l.pool.end(old)
	}
}

// lease takes the session key of a unit of a step that names an agent,
// waiting while another unit uses it, then the unit's slots. The returned
// function gives back both once the unit ends; the session stays live with
// no slot until its lifetime closes it. A step with no named agent gets no
// lease and takes only its slots.
func (r *run) lease(ctx context.Context, n *node, t *Task) (*Lease, func(), error) {
	s := n.step
	a := namedAgent(r.e.File, s)
	if a == nil {
		release, err := r.acquire(ctx, s, s.LimitKey())
		return nil, release, err
	}
	var item *int
	if t.HasItem {
		i := t.Index
		item = &i
	}
	key := SessionKey(a.Lifetime, a.Name, r.e.Within, s.Name, item)
	unlock, err := r.pool.lock(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	owner, scoped := r, false
	switch {
	case a.Lifetime == spec.LifetimeRun:
		owner = nil
	case a.Lifetime == spec.LifetimeItem && item == nil && len(r.e.Within) > 0:
		owner, scoped = nil, true
	}
	release, err := r.acquire(ctx, s, r.e.File.AgentLimitKey(a))
	if err != nil {
		unlock()
		return nil, nil, err
	}
	r.pool.hold(key, func() *entry {
		return &entry{agent: a.Name, lifetime: a.Lifetime, owner: owner, scope: ItemPath(r.e.Within, s.Name, nil), scoped: scoped, step: s.Name, item: item}
	})
	l := &Lease{Agent: a.Name, Lifetime: a.Lifetime, Key: key, pool: r.pool, renewed: func(why string) {
		fmt.Fprintf(r.output, "looprail: step %s: %s\n", s.Name, why)
		select {
		case r.msgs <- msg{kind: msgSession, n: n, note: why}:
		case <-r.ctx.Done():
		}
	}, warn: func(err error) {
		fmt.Fprintf(r.output, "looprail: step %s: %v\n", s.Name, err)
	}}
	return l, func() {
		r.pool.settle(key)
		release()
		unlock()
	}, nil
}

// talkKey is a session a person may talk to about a gate's failure, and the
// agent step whose session it is. It is read on the engine's goroutine, so
// it may be used on any.
type talkKey struct {
	key   string
	node  *node
	agent *spec.NamedAgent
	item  *int
	loop  int
	dir   string // the folder of the step's last unit, or of item's in it
	cwd   string
}

// talkKeys are the sessions a person may talk to about gate n's failure: of
// its on_fail target's named agent, then of its own. A for_each step whose
// agent's lifetime is not the run has a session per item, so it gives those
// of the items that failed, in item order: the failure names the first.
// The on_fail target's items are taken to be n's, by index, as when both
// iterate one list. None when n is not a gate.
func (r *run) talkKeys(n *node, sc *scope) []talkKey {
	if n.step.Kind != spec.KindShellGate && n.step.Kind != spec.KindAgentGate {
		return nil
	}
	var failed []*int
	for i, it := range n.st.Items {
		if it.Status == Failed {
			failed = append(failed, &i)
		}
	}
	var keys []talkKey
	for _, m := range []*node{r.byName[n.step.OnFail], n} {
		if m == nil {
			continue
		}
		a := namedAgent(r.e.File, m.step)
		if a == nil {
			continue
		}
		items := []*int{nil}
		if m.step.ForEachRef != nil && a.Lifetime != spec.LifetimeRun {
			items = failed
		}
		for _, item := range items {
			keys = append(keys, r.talkKey(m, a, sc, item))
		}
	}
	return keys
}

func (r *run) talkKey(m *node, a *spec.NamedAgent, sc *scope, item *int) talkKey {
	if item != nil && *item < len(m.st.Each) {
		sc = sc.withEach(m.st.Each[*item], *item)
	}
	cwd, err := m.step.CwdT.Plain(sc)
	if err != nil {
		fmt.Fprintf(r.output, "looprail: step %s: the cwd of a talk to its session: %v; its file changes are not shown\n", m.step.Name, err)
	}
	dir := r.lastDir(m)
	if item != nil {
		dir = filepath.Join(dir, "items", strconv.Itoa(*item))
	}
	return talkKey{key: SessionKey(a.Lifetime, a.Name, r.e.Within, m.step.Name, item), node: m, agent: a, item: item,
		loop: m.st.Loops, dir: dir, cwd: cwd}
}

// liveKey is the first of keys whose session a person can talk to, or none.
func (p *Pool) liveKey(keys []talkKey) talkKey {
	for _, k := range keys {
		if p.talker(k.key) != nil {
			return k
		}
	}
	return talkKey{}
}

func namedAgent(f *spec.File, s *spec.Step) *spec.NamedAgent {
	if s.KindLimit() != spec.KindLimitAgent || s.Agent == nil {
		return nil
	}
	return f.NamedAgent(s.Agent.Name)
}

// sessionKey is the key of the session n's named agent keeps between its
// units, when one key serves the whole step: a for_each step's items have
// their own unless the agent's lifetime is the run.
func (r *run) sessionKey(n *node) (string, bool) {
	a := namedAgent(r.e.File, n.step)
	if a == nil || n.step.ForEachRef != nil && a.Lifetime != spec.LifetimeRun {
		return "", false
	}
	return SessionKey(a.Lifetime, a.Name, r.e.Within, n.step.Name, nil), true
}

// closeSessions closes the "step" and "item" sessions of this run that no
// step will use again. Their records go too, unless the run is stopping,
// when a step that would use one again may yet run once it continues.
func (r *run) closeSessions() {
	var ended []string
	r.pool.close(func(key string, e *entry) bool {
		if e.owner != r || !r.ended(e) {
			return false
		}
		ended = append(ended, key)
		return true
	})
	if r.stopping || r.ctx.Err() != nil {
		return
	}
	for _, key := range ended {
		if err := r.pool.remember(key, nil); err != nil {
			fmt.Fprintf(r.output, "looprail: forgetting the session %s in the run folder: %v\n", key, err)
		}
	}
}

// ended reports that no step of the run will use e again: a "step" key once
// its step, or that item of it, is done; an "item" key once every step of the
// agent is done with the item.
func (r *run) ended(e *entry) bool {
	switch e.lifetime {
	case spec.LifetimeStep:
		n := r.byName[e.step]
		return n != nil && r.doneWith(n, e.item)
	case spec.LifetimeItem:
		for _, n := range r.nodes {
			if (n.step.ForEachRef != nil) != (e.item != nil) || !r.usesItemAgent(n, e.agent) {
				continue
			}
			if !r.doneWith(n, e.item) {
				return false
			}
		}
		return true
	}
	return false
}

func (r *run) usesItemAgent(n *node, agent string) bool {
	if n.step.Child != nil {
		a := n.step.Child.NamedAgent(agent)
		return a != nil && a.Lifetime == spec.LifetimeItem && n.step.Child.NamesAgent(agent)
	}
	a := namedAgent(r.e.File, n.step)
	return a != nil && a.Name == agent && a.Lifetime == spec.LifetimeItem
}

// doneWith reports that n will not run item again: it will not run again,
// or it still runs and that item of it is done. A later loop of n starts the
// item on a fresh session, so the finished items of a for_each step close
// their sessions while other items still run.
func (r *run) doneWith(n *node, item *int) bool {
	if !r.mayRunAgain(n) {
		return true
	}
	if item == nil || !n.running || *item >= len(n.st.Items) {
		return false
	}
	st := n.st.Items[*item].Status
	return st == Passed || st == Skipped
}

// mayRunAgain reports that n has not settled, or that a step that may send
// the run back to it is still to settle, such as a gate asking a person
// about its failure.
func (r *run) mayRunAgain(n *node) bool {
	if !settled(n) {
		return true
	}
	for _, g := range r.nodes {
		if g.step.OnFail == "" {
			continue
		}
		target := r.byName[g.step.OnFail]
		if g.step.Ahead {
			if settled(target) && settled(g) {
				continue
			}
			target = g
		} else if settled(g) {
			continue
		}
		if r.downstream(target)[n] {
			return true
		}
	}
	return false
}

func settled(n *node) bool {
	return !n.running && n.st.Status != Pending && n.st.Status != Running
}

// endSessions closes the sessions this run owns when it ends, and every
// session when the pool is its own.
func (r *run) endSessions() {
	if Killed(r.ctx) {
		r.pool.killed.Store(true)
	}
	if r.e.Pool == nil {
		r.pool.Close()
		return
	}
	r.pool.close(func(_ string, e *entry) bool { return e.owner == r })
}
