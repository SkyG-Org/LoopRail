package web2

import (
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// withEvents is an edit that adds evs after line n.
func withEvents(n int, evs ...any) edit {
	return func(at int, v any) []any {
		if at == n {
			return append([]any{v}, evs...)
		}
		return []any{v}
	}
}

// nowPart is the Now strip of the replay's page, as the server sends it.
func nowPart(t *testing.T, r *replay) string {
	t.Helper()
	u, err := UpdateOf(r.view(Input{}))
	if err != nil {
		t.Fatal(err)
	}
	return u.Parts["now"]
}

// A copy of a real run with status events added shows the latest update
// in the Now strip, as the operator's, its estimate counted to the render
// and its text rendered; the earlier one is under it, and an update with
// no estimate says the operator cannot tell yet.
func TestTheNowStripShowsTheOperatorsStatus(t *testing.T) {
	const at = 400
	plainRun := replayRun(t, "single_ticket", atLine(at))
	now := plainRun.now
	if plainRun.run.Operator == nil {
		t.Fatal("the replay has no operator")
	}
	before := nowPart(t, plainRun)
	if strings.Contains(before, "opstat") || plainRun.view(Input{}).Now.Status != nil {
		t.Errorf("a run with no update draws one:\n%s", before)
	}

	first := &events.Operator{Event: "operator", Kind: "status", Headline: "Planning the change", Confidence: "low"}
	second := &events.Operator{Event: "operator", Kind: "status", Headline: "**Tests** pass, review <b>next</b>",
		Detail: "The coder finished round 2.\n\nThe gate sent it back once.", Worries: []string{"The `lint` gate is slow", "Flaky <i>e2e</i>"},
		ETA: &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute), Basis: "the *last* two rounds"}, Confidence: "medium"}
	r := replayEdited(t, "single_ticket", atLine(at), withEvents(100, first, second))
	s := r.view(Input{}).Now.Status
	if s == nil || s.ETA != "about 12 to 20 min more" || !s.Known || s.Basis != "the last two rounds" || len(s.Earlier) != 1 || s.Earlier[0].Line != "Planning the change" {
		t.Fatalf("status %+v", s)
	}
	part := nowPart(t, r)
	for _, want := range []string{
		`<span class="opby">Operator</span> <b><strong>Tests</strong> pass, review &lt;b&gt;next&lt;/b&gt;</b>`,
		`<div class="opdetail md"><p>The coder finished round 2.</p>`,
		`<li>The <code>lint</code> gate is slow</li><li>Flaky &lt;i&gt;e2e&lt;/i&gt;</li>`,
		`<p class="opeta" title="the last two rounds">The operator's estimate: about 12 to 20 min more <span class="conf op">medium confidence</span></p>`,
		`<details class="opearlier" data-keep="operator-earlier"><summary>Earlier updates · 1</summary><ol><li title="Planning the change">Planning the change</li></ol></details>`,
	} {
		if !strings.Contains(part, want) {
			t.Errorf("the strip holds no %s:\n%s", want, part)
		}
	}
	head, rest, _ := strings.Cut(part, "\n<section class=\"opstat\"")
	_, tail, _ := strings.Cut(rest, "</section>")
	if head+tail != before {
		t.Errorf("the strip, but for the update, is not as before:\n%s", firstDiff(before, head+tail))
	}

	third := &events.Operator{Event: "operator", Kind: "status", Headline: "Waiting on the gate", Confidence: "low"}
	r = replayEdited(t, "single_ticket", atLine(at), withEvents(100, first, second, third))
	part = nowPart(t, r)
	if !strings.Contains(part, "The operator's estimate: it cannot tell yet") || !strings.Contains(part, "Earlier updates · 2</summary><ol><li title=\"Tests pass, review ‹b›next‹/b›\">") {
		t.Errorf("an update with no estimate, or the earlier ones newest first:\n%s", part)
	}

	ended := replayEdited(t, "single_ticket", nil, withEvents(100, first, second))
	if ended.view(Input{}).Now.Status != nil {
		t.Error("a run that ended shows the operator's last update")
	}
}
