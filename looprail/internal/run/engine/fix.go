package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// failureCase is one failure that went to a person, from the step failing
// until the run moves again: what the person is shown, the operator's
// investigations, the fix steps they led to, and what its Resolution
// reports. The engine's loop owns it, except while a takeOver of it runs,
// which alone uses it then.
type failureCase struct {
	failed Result
	at     time.Time
	// failure is what the person is shown, kept over every ask.
	failure *Failure
	asked   time.Time
	// inv is the current investigation, made once fixes fix steps had
	// run, invFixes, and prior the response of the one before it, with no
	// fix, which dresses the question until inv's lands.
	inv      *investigation
	invFixes int
	prior    *OperatorResponse
	// fixes counts the fix steps a person chose and ran says one ran. fix
	// is the last one that ran, fixNumber its proposal, and fixErr why the
	// last failed or could not start.
	fixes     int
	ran       bool
	fix       *node
	fixName   string
	fixNumber int
	fixErr    error
	// failedFix is the fix step that last failed, which the operator
	// investigates the failure again with.
	failedFix *FailedFix
	// answer is the answer that moved the run, when it came, and the
	// answer the question it answered recommended.
	answer, recommended string
	answered            time.Time
}

// moved notes the answer that moves the run on from the question shown.
func (fc *failureCase) moved(action string, shown Question) {
	fc.answer, fc.answered = action, time.Now()
	if op := shown.Failure.Operator; op != nil && op.Recommended != nil {
		fc.recommended = op.Recommended.Choice
	}
}

// fixFailed shows the person why the fix step did not pass, and keeps it
// for the operator to investigate the failure again with.
func (fc *failureCase) fixFailed(err error) {
	fc.fixErr = err
	ff := &FailedFix{Number: fc.fixNumber, Error: err.Error(), Tried: fc.fixes}
	fc.failedFix = ff
	if fc.fix == nil {
		fc.failure.SessionError = fmt.Sprintf("the fix step could not run: %v", err)
		return
	}
	f := FailureOf(err)
	ff.Step, ff.Error, ff.Log = fc.fixName, f.Error, f.Log
	fc.failure.SessionError = fmt.Sprintf("the fix step %s failed: %s", fc.fixName, f.Error)
	if f.Log != "" {
		fc.failure.SessionError += "; its log: " + f.Log
	}
}

// again says the last fix step of fc failed and fc may run another, which
// the current investigation, made before it ran, cannot propose.
func (fc *failureCase) again() bool {
	return fc.fixErr != nil && fc.fixes < MaxFixSteps && fc.invFixes < fc.fixes
}

// dress is q with what the operator brought to its failure: its response,
// else the earlier investigation's, the fix choice while the failure may
// run a fix step the response proposes and that did not run yet, and once
// one passed, retry recommended.
func (fc *failureCase) dress(q Question, resp *OperatorResponse) Question {
	if resp == nil {
		resp = fc.prior
	}
	if resp == nil {
		return q
	}
	op := *resp
	offer := op.Fix != nil && op.Fix.Number != fc.fixNumber && fc.fixes < MaxFixSteps && (fc.fixes == 0 || fc.fixErr != nil)
	switch {
	case offer:
		q.Choices = append(slices.Clone(q.Choices), ActionFix)
	case fc.fixes == 0:
	case fc.fixErr == nil && slices.Contains(q.Choices, ActionRetry):
		op.Fix = nil
		op.Recommended = &Recommendation{Choice: ActionRetry, Evidence: fmt.Sprintf("the fix step %s passed", fc.fixName)}
	default:
		op.Fix = nil
		if op.Recommended != nil && !slices.Contains(q.Choices, op.Recommended.Choice) {
			op.Recommended = nil
		}
	}
	f := *q.Failure
	f.Operator = &op
	q.Failure = &f
	return q
}

// investigation is the operator's investigation of one failure. It runs
// while the failure's question stays open, and the run never waits for it:
// its response dresses every ask of the failure after it lands, and
// revises the one open then when the Attention is a Reviser.
type investigation struct {
	op      Operator
	reviser Reviser
	dress   func(Question, *OperatorResponse) Question
	failed  func(error)
	started bool
	cancel  context.CancelFunc

	mu   sync.Mutex
	resp *OperatorResponse
	// base is the open question as the engine built it, and shown as the
	// person sees it. Both are nil between asks.
	base, shown *Question
}

// investigation is fc's current one, made on its first ask, and made again
// on the first ask after a fix step failed while fc may run another: the
// operator investigates the failure again, with that fix step's result in
// the question, never the fix step as a failure of its own. It
// investigates nothing with no operator.
func (r *run) investigation(n *node, fc *failureCase) *investigation {
	if fc.inv != nil && !fc.again() {
		return fc.inv
	}
	if fc.inv != nil {
		if resp := fc.inv.response(); resp != nil {
			prior := *resp
			prior.Fix = nil
			fc.prior = &prior
		}
	}
	v := &investigation{dress: fc.dress, failed: func(err error) {
		fmt.Fprintf(r.output, "looprail: step %s: the operator's investigation failed: %v\n", n.step.Name, err)
	}}
	if n.fixOf == nil {
		v.op = r.e.Operator
	}
	v.reviser, _ = r.e.Attention.(Reviser)
	fc.inv, fc.invFixes = v, fc.fixes
	return v
}

// ask opens base and returns it as the person is to see it.
func (v *investigation) ask(base Question) Question {
	v.mu.Lock()
	defer v.mu.Unlock()
	shown := v.dress(base, v.resp)
	v.base, v.shown = &base, &shown
	return shown
}

// answered closes the open question and returns it as the person last saw
// it, revised or not.
func (v *investigation) answered() Question {
	v.mu.Lock()
	defer v.mu.Unlock()
	shown := *v.shown
	v.base, v.shown = nil, nil
	return shown
}

func (v *investigation) response() *OperatorResponse {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.resp
}

// begin starts the investigation of q, the failure's first question, once.
func (v *investigation) begin(ctx context.Context, q Question) {
	if v.op == nil || v.started {
		return
	}
	v.started = true
	ctx, v.cancel = context.WithCancel(ctx)
	go func() {
		resp, err := v.op.Investigate(ctx, q)
		switch {
		case err != nil && ctx.Err() == nil:
			v.failed(err)
		case err == nil && resp != nil:
			v.land(resp)
		}
	}()
}

// land keeps resp and revises the open question with it. A response that
// lands between an ask being opened and being posted is lost on that ask's
// screen, and dresses the next.
func (v *investigation) land(resp *OperatorResponse) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.resp = resp
	if v.base == nil || v.reviser == nil {
		return
	}
	shown := v.dress(*v.base, resp)
	v.shown = &shown
	v.reviser.Revise(shown)
}

// stop cancels the investigation if it still runs: the person answered
// first.
func (v *investigation) stop() {
	if v.cancel != nil {
		v.cancel()
	}
}

// fixRequest is a person's answer fix: the proposal to run, and the text
// that replaces its commands or brief when they gave one.
type fixRequest struct {
	proposal FixProposal
	text     string
}

// runFix adds the fix step a person chose for n's failure to this run and
// starts it. A fix step that cannot start sends the question back.
func (r *run) runFix(n *node, req *fixRequest) {
	fc := n.fc
	fc.fixes++
	fc.fix, fc.fixName, fc.fixNumber, fc.fixErr = nil, "", req.proposal.Number, nil
	if r.stopping {
		return
	}
	fx, body, err := r.fixNode(n, req)
	if err != nil {
		fmt.Fprintf(r.output, "looprail: step %s: %v\n", n.step.Name, err)
		fc.fixFailed(err)
		r.failover(n)
		return
	}
	fc.fix, fc.fixName, fc.ran = fx, fx.st.Name, true
	r.nodes = append(r.nodes, fx)
	r.byName[fx.st.Name] = fx
	if rec, ok := r.e.Operator.(OperatorRecorder); ok {
		rec.Record(OperatorEvent{Kind: OperatorFix, Step: n.step.Name, Text: fx.st.Name + ": " + body, Edited: req.text != ""})
	}
	fx.st.Loops = 1
	r.launch(fx, r.scope(), nil)
}

// fixNode is the fix step of req for n, and what it runs: its commands, one
// per line, or its script as one command, then its verify commands, or its
// brief.
func (r *run) fixNode(n *node, req *fixRequest) (*node, string, error) {
	p := req.proposal
	name := "fix-" + strconv.Itoa(p.Number)
	if r.byName[name] != nil {
		return nil, "", fmt.Errorf("the run already has a step named %s", name)
	}
	commands, brief := p.Commands, p.Brief
	switch {
	case req.text == "":
	case p.Kind != spec.KindShell:
		commands, brief = nil, req.text
	case p.Script:
		commands = []string{strings.TrimSpace(req.text)}
	default:
		commands = lines(req.text)
	}
	if p.Kind == spec.KindShell {
		commands = append(slices.Clone(commands), p.Verify...)
	}
	var agent *spec.Agent
	if p.Kind == spec.KindAgent {
		agent = r.fixAgent(n)
	}
	s, err := spec.FixStep(name, p.Kind, p.Description, commands, brief, n.step, agent)
	if err != nil {
		return nil, "", err
	}
	fx := &node{step: s, st: StepState{Name: name, Kind: s.Kind, Status: Pending, Runtime: runtimeOf(s)}, fixOf: n}
	fx.st.Model, fx.st.Brief, fx.st.Input = describe(r.e.File, s)
	fx.st.Input = cmp.Or(fx.st.Input, summaryLine(s.Description))
	return fx, cmp.Or(brief, strings.Join(commands, "\n")), nil
}

// fixAgent is the agent an agent fix of n runs: n's own, else that of the
// nearest agent step n needs, else the operator's.
func (r *run) fixAgent(n *node) *spec.Agent {
	if isAgent(n.step) && n.step.Agent != nil {
		return n.step.Agent
	}
	if up := upstreamAgent(n); up != nil && up.step.Agent != nil {
		return up.step.Agent
	}
	if o := r.e.File.Operator; o != nil {
		return o.Agent
	}
	return nil
}

func lines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// fixDone settles a fix step that ended and asks its failure's question
// again: with its error and log when it failed. A failure the run moved on
// from, or a run that stops, is not asked about again.
func (r *run) fixDone(fx *node, out outcome) {
	res := out.res
	fx.st.Outputs, fx.st.Usage, fx.st.Status = res.Outputs, res.Usage, Passed
	if res.Err != nil {
		fx.st.Status, fx.st.Error = Failed, res.Err.Error()
	}
	r.emit(fx, nil)
	if r.ctx.Err() != nil {
		r.stopping = true
	}
	n := fx.fixOf
	if r.stopping || n.fc == nil || n.fc.fix != fx {
		return
	}
	if res.Err != nil {
		n.fc.fixFailed(res.Err)
	}
	r.failover(n)
}

// resolved reports how n's failure was resolved, once the run moved on
// from it, and ends the failure. A failure no person answered reports
// none.
func (r *run) resolved(n *node) {
	fc := n.fc
	n.fc = nil
	if fc == nil || fc.answer == "" || r.e.Resolved == nil {
		return
	}
	res := Resolution{Step: n.step.Name, Failed: fc.at, Asked: fc.asked, Answered: fc.answered, Moving: time.Now(),
		Answer: fc.answer, Recommended: fc.recommended, Fixed: fc.ran}
	resp := fc.prior
	if fc.inv != nil && fc.inv.response() != nil {
		resp = fc.inv.response()
	}
	if resp != nil {
		res.Verdict = resp.Verdict
	}
	r.e.Resolved(res)
}
