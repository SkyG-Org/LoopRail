package harness

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
)

// compactions collects what OnCompaction heard.
type compactions struct {
	mu    sync.Mutex
	heard []Compaction
}

func (c *compactions) add(cp Compaction) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.heard = append(c.heard, cp)
}

func (c *compactions) all() []Compaction {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Compaction(nil), c.heard...)
}

// compactTurn runs one turn of a fake started with flags, and returns the
// turn, its stderr, the compactions it heard and its error.
func compactTurn(t *testing.T, readOnly bool, reply string, flags ...string) (Turn, string, []Compaction, error) {
	t.Helper()
	heard := &compactions{}
	s, stderr, err := startSpec(t, Spec{ReadOnly: readOnly, OnCompaction: heard.add}, append(flags, "-reply", reply)...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	turn, err := s.Prompt(ctx, "review")
	return turn, stderr.String(), heard.all(), err
}

const compactedOutput = `{"trigger":"auto","preTokens":182000,"postTokens":41000,"durationMs":12300}`

func TestAReadOnlySessionCompacts(t *testing.T) {
	for _, shape := range []string{"claude", "codex"} {
		t.Run(shape, func(t *testing.T) {
			before := acptest.Script("compact:"+shape+":c-1", "compacted:c-1:in_progress", "compacted:c-1:completed:"+compactedOutput)
			turn, stderr, heard, err := compactTurn(t, true, `{"ok":true}`, "-before", before)
			if err != nil {
				t.Fatalf("the compaction ended the turn: %v\n%s", err, stderr)
			}
			if turn.Text != "Done.\n"+`{"ok":true}` {
				t.Errorf("last message %q", turn.Text)
			}
			if strings.Contains(stderr, "looprail: refused") {
				t.Errorf("the compaction was refused: %s", stderr)
			}
			want := []Compaction{
				{ID: "c-1", Status: CompactionStarted},
				{ID: "c-1", Status: CompactionCompleted, Trigger: "auto", Before: 182000, After: 41000, Duration: 12300 * time.Millisecond},
			}
			if !equalCompactions(heard, want) {
				t.Errorf("heard %+v, want %+v", heard, want)
			}
			if !strings.Contains(stderr, "looprail: compaction completed (auto): 182000 to 41000 tokens in 12.3s\n") {
				t.Errorf("stderr holds no compaction line: %s", stderr)
			}
		})
	}
}

func TestACompactionEnds(t *testing.T) {
	for _, tt := range []struct {
		name string
		end  string
		want Compaction
		line string
	}{
		{"failed with an error", `compacted:c-1:failed:{"trigger":"manual","error":"the prompt is too long"}`,
			Compaction{ID: "c-1", Status: CompactionFailed, Trigger: "manual", Error: "the prompt is too long"}, "compaction failed (manual): the prompt is too long"},
		{"completed with an error", `compacted:c-1:completed:{"error":"no summary"}`,
			Compaction{ID: "c-1", Status: CompactionFailed, Error: "no summary"}, "compaction failed: no summary"},
		{"no rawOutput", "compacted:c-1:completed", Compaction{ID: "c-1", Status: CompactionCompleted}, "compaction completed"},
		{"a rawOutput of another shape", `compacted:c-1:completed:{"preTokens":"many"}`, Compaction{ID: "c-1", Status: CompactionCompleted}, "compaction completed"},
		{"a rawOutput that is no object", `compacted:c-1:completed:"done"`, Compaction{ID: "c-1", Status: CompactionCompleted}, "compaction completed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, heard, err := compactTurn(t, true, "{}", "-before", acptest.Script("compact:claude:c-1", tt.end))
			if err != nil {
				t.Fatalf("turn: %v\n%s", err, stderr)
			}
			if want := []Compaction{{ID: "c-1", Status: CompactionStarted}, tt.want}; !equalCompactions(heard, want) {
				t.Errorf("heard %+v, want %+v", heard, want)
			}
			if !strings.Contains(stderr, "looprail: "+tt.line+"\n") {
				t.Errorf("stderr has no %q: %s", tt.line, stderr)
			}
		})
	}
}

func TestACompactionBetweenTurnsIsHeard(t *testing.T) {
	heard := &compactions{}
	s, _, err := startSpec(t, Spec{ReadOnly: true, OnCompaction: heard.add},
		"-reply", "{}", "-after", acptest.Script("compact:claude:idle", "compacted:idle:completed:"+compactedOutput))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(heard.all()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := heard.all(); len(got) != 2 || got[1].Status != CompactionCompleted || got[1].Before != 182000 {
		t.Errorf("heard %+v", got)
	}
}

func TestAFallingContextIsACompaction(t *testing.T) {
	for _, tt := range []struct {
		name   string
		before string
		want   []Compaction
	}{
		{"a sharp fall", acptest.Script("usage:150000:200000", "usage:40000:200000"),
			[]Compaction{{Status: CompactionCompleted, Before: 150000, After: 40000, Inferred: true}}},
		{"a small fall", acptest.Script("usage:150000:200000", "usage:140000:200000"), nil},
		{"a third of a small context", acptest.Script("usage:12000:200000", "usage:3000:200000"), nil},
		{"a growing context", acptest.Script("usage:40000:200000", "usage:150000:200000"), nil},
		{"after a compaction call", acptest.Script("usage:150000:200000", "compact:codex:c-1", "compacted:c-1:completed:"+compactedOutput, "usage:40000:200000"),
			[]Compaction{
				{ID: "c-1", Status: CompactionStarted},
				{ID: "c-1", Status: CompactionCompleted, Trigger: "auto", Before: 182000, After: 41000, Duration: 12300 * time.Millisecond},
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, heard, err := compactTurn(t, false, "{}", "-before", tt.before)
			if err != nil {
				t.Fatal(err)
			}
			if !equalCompactions(heard, tt.want) {
				t.Errorf("heard %+v, want %+v", heard, tt.want)
			}
			if tt.name == "a sharp fall" && !strings.Contains(stderr, "looprail: compaction seen: the context fell from 150000 to 40000 tokens\n") {
				t.Errorf("stderr %s", stderr)
			}
		})
	}
}

func equalCompactions(a, b []Compaction) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCompactionLine(t *testing.T) {
	for _, tt := range []struct {
		c    Compaction
		want string
	}{
		{Compaction{Status: CompactionStarted, Trigger: "auto"}, "compaction started (auto)"},
		{Compaction{Status: CompactionStarted}, "compaction started"},
		{Compaction{Status: CompactionCompleted, Trigger: "auto", Before: 182000, After: 41000, Duration: 12300 * time.Millisecond},
			"compaction completed (auto): 182000 to 41000 tokens in 12.3s"},
		{Compaction{Status: CompactionCompleted, Before: 182000, After: 41000}, "compaction completed: 182000 to 41000 tokens"},
		{Compaction{Status: CompactionCompleted, Trigger: "manual", Duration: 2 * time.Second}, "compaction completed (manual) in 2.0s"},
		{Compaction{Status: CompactionFailed, Trigger: "auto", Error: "boom"}, "compaction failed (auto): boom"},
		{Compaction{Status: CompactionFailed}, "compaction failed"},
		{Compaction{Status: CompactionCompleted, Before: 150000, After: 40000, Inferred: true}, "compaction seen: the context fell from 150000 to 40000 tokens"},
	} {
		if got := tt.c.Line(); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt.c, got, tt.want)
		}
	}
}

func TestGateMayCompact(t *testing.T) {
	think, execute := acp.ToolKindThink, acp.ToolKindExecute
	named := func(tool string) map[string]any {
		return map[string]any{"claudeCode": map[string]any{"toolName": tool}}
	}
	for _, c := range []struct {
		name  string
		kind  *acp.ToolKind
		title string
		meta  map[string]any
		want  bool
	}{
		{"claude's shape", &think, "Compact conversation", named("compact"), true},
		{"codex's shape", &think, "Compact conversation", nil, true},
		{"a think call named Agent", &think, "Explore the code", named("Agent"), false},
		{"a task tool", &think, "Compact conversation", named("TaskCreate"), false},
		{"another kind", &execute, "Compact conversation", nil, false},
		{"another kind named compact", &execute, "Compact conversation", named("compact"), false},
		{"titled so but named Agent", &think, "Compact conversation", named("Agent"), false},
		{"a title in another case", &think, "compact conversation", nil, false},
		{"another title with no name", &think, "Compact the conversation", nil, false},
		{"no kind", nil, "Compact conversation", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := (&client{}).gateMay(c.kind, c.title, c.meta); got != c.want {
				t.Errorf("gateMay(%v, %q, %v) = %v", c.kind, c.title, c.meta, got)
			}
		})
	}
}

// lastJSON is what a step's Final does: it parses the last JSON object of
// the message.
func lastJSON(text string) (map[string]any, bool) {
	i := strings.LastIndex(text, "{")
	for ; i >= 0; i = strings.LastIndex(text[:i], "{") {
		var v map[string]any
		if json.Unmarshal([]byte(text[i:]), &v) == nil {
			return v, true
		}
	}
	return nil, false
}

func TestCompactionNoticesAreNotTheLastMessage(t *testing.T) {
	const reply = `{"verdict":"ok"}`
	piStart := "Context nearing limit, running automatic compaction..."
	piEnd := "Automatic compaction finished; the context was summarized."
	codex := "*Context compacted to fit the model's context window.*"
	for _, tt := range []struct {
		name  string
		flags []string
	}{
		{"pi starting, before the reply", []string{"-before", acptest.Script("say:\n\n" + piStart + "\n\n")}},
		{"pi finished, before the reply", []string{"-before", acptest.Script("say:" + piEnd + "\n\n")}},
		{"codex, before the reply", []string{"-before", acptest.Script("say:" + codex + "\n\n")}},
		{"a notice with no newline", []string{"-before", acptest.Script("say:" + codex)}},
		{"split over chunks", []string{"-before", acptest.Script("say:Context nearing limit, ", "say:running automatic", "say: compaction...\n")}},
		{"pi's two, before the reply", []string{"-before", acptest.Script("say:"+piStart+"\n", "say:"+piEnd+"\n")}},
		{"between the reply's chunks", []string{"-between", acptest.Script("say:" + codex + "\n\n")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			heard := &compactions{}
			s, _, err := startSpec(t, Spec{OnCompaction: heard.add, Final: func(text string) bool {
				_, ok := lastJSON(text)
				return ok
			}}, append(tt.flags, "-reply", reply)...)
			if err != nil {
				t.Fatal(err)
			}
			turn, err := s.Prompt(context.Background(), "go")
			if err != nil {
				t.Fatal(err)
			}
			want := "Done.\n" + reply
			if turn.Text != want {
				t.Errorf("last message %q, want %q", turn.Text, want)
			}
			if got := s.client.lastText(); got != want {
				t.Errorf("lastText %q, want %q", got, want)
			}
			if v, ok := lastJSON(s.client.lastText()); !ok || v["verdict"] != "ok" {
				t.Errorf("Final parsed %v from %q", v, s.client.lastText())
			}
			if got := heard.all(); len(got) != 0 {
				t.Errorf("a notice recorded %+v", got)
			}
		})
	}
}

func TestAReplyThatMentionsCompactionIsKept(t *testing.T) {
	for _, reply := range []string{
		"The Automatic compaction finished; step is fine.\n{}",
		"I saw *Context compacted to fit the model's context window.* in the log.\n{}",
		"Note: Context nearing limit, running automatic compaction... was logged.",
	} {
		turn, _, _, err := compactTurn(t, false, reply)
		if err != nil {
			t.Fatal(err)
		}
		if turn.Text != "Done.\n"+reply {
			t.Errorf("last message %q, want %q", turn.Text, "Done.\n"+reply)
		}
	}
}

func TestMessageDropsNoticeLines(t *testing.T) {
	for _, tt := range []struct {
		chunks []string
		want   string
	}{
		{[]string{"a\n", "Automatic compaction finished; x\n", "b"}, "a\nb"},
		{[]string{"a\nAutomatic compaction ", "finished; x\nb"}, "a\nb"},
		{[]string{"a\n", "Automatic compaction finished; x"}, "a\n"},
		{[]string{"Automatic compaction finished;"}, ""},
		{[]string{"say Automatic compaction finished; x\n"}, "say Automatic compaction finished; x\n"},
		{[]string{"a", "\n\n", "b"}, "a\n\nb"},
	} {
		var m message
		for _, c := range tt.chunks {
			m.write(c)
		}
		if got := m.String(); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.chunks, got, tt.want)
		}
	}
}
