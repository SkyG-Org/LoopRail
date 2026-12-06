package kinds

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// askRecord is a question and, unless answer is nil, its answer, as the
// run's own log holds them.
type askRecord struct {
	step   string
	item   *int
	text   string
	q      logs.QuestionData
	answer *logs.AnswerData
	// answerText is the answer record's text.
	answerText string
}

// writeSession writes recs to the run folder dir as one session of the run.
func writeSession(t *testing.T, dir string, recs ...askRecord) {
	t.Helper()
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := l.Run(nil)
	for _, r := range recs {
		w.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: r.step, Item: r.item, Text: r.text, Data: r.q})
		if r.answer != nil {
			w.Write(logs.Entry{Source: logs.SourceHuman, Kind: logs.KindAnswer, Step: r.step, Item: r.item, Text: r.answerText, Data: *r.answer})
		}
	}
	w.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

func agentQ(id, kind string, options ...logs.QuestionOption) logs.QuestionData {
	return logs.QuestionData{ID: id, Source: engine.SourceAgent, Kind: kind, Options: options}
}

func TestAContinuedRunTellsTheStepTheQuestionsAlreadyAnswered(t *testing.T) {
	dir := t.TempDir()
	one := 1
	base := agentQ("1-1", "choice", logs.QuestionOption{ID: "main"}, logs.QuestionOption{ID: "dev"})
	base.Prompt = "Which base?"
	// The records but the first have no prompt, as a log written before
	// the field: they list their text.
	writeSession(t, dir,
		askRecord{step: "fix", text: "Which base?\n\nAnswer with one option's id.\n\n- `main`\n- `dev`",
			q: base, answer: &logs.AnswerData{ID: "1-1", Choice: "dev"}, answerText: "dev"},
		askRecord{step: "fix", text: "Unanswered?", q: agentQ("1-2", "text")},
		askRecord{step: "other", text: "Another step's?", q: agentQ("1-3", "text"),
			answer: &logs.AnswerData{ID: "1-3"}, answerText: "no"},
		askRecord{step: "fix", item: &one, text: "An item's?", q: agentQ("1-4", "text"),
			answer: &logs.AnswerData{ID: "1-4"}, answerText: "no"},
		askRecord{step: "fix", text: "A failure's", q: logs.QuestionData{ID: "1-5", Choices: []string{"retry"}},
			answer: &logs.AnswerData{ID: "1-5", Choice: "retry"}, answerText: "retry"},
		askRecord{step: "fix", text: "Send the notes.", q: agentQ("1-6", "text"),
			answer: &logs.AnswerData{ID: "1-6", Files: []string{"/home/p/notes.txt"}}, answerText: "here they are"},
	)
	stored := filepath.Join(dir, "questions", "1-6", "notes.txt")
	if err := os.MkdirAll(filepath.Dir(stored), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stored, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSession(t, dir,
		askRecord{step: "fix", text: "Ship it?", q: agentQ("2-1", "confirm"),
			answer: &logs.AnswerData{ID: "2-1", Declined: true}, answerText: ""},
	)
	writeSession(t, dir) // the continued run

	tk := &engine.Task{Step: &spec.Step{Name: "fix", Kind: spec.KindAgent}, Attention: &person{}, RunDir: dir}
	got, err := AnsweredPrompt(tk)
	if err != nil {
		t.Fatal(err)
	}
	want := "\nAn earlier run of this step asked a person these questions with ask_human, and they were answered. Do not ask them again: use these answers.\n" +
		"\n- Question (choice): Which base?\n  Answer: \"dev\"\n" +
		"\n- Question (text): Send the notes.\n  Answer: \"here they are\"\n  Files: " + stored + "\n" +
		"\n- Question (confirm): Ship it?\n  The person declined to answer, leaving it to you: go on with your best judgment and state the assumption you made.\n"
	if got != want {
		t.Errorf("prompt\n%s\nwant\n%s", got, want)
	}

	item := &engine.Task{Step: &spec.Step{Name: "fix", Kind: spec.KindAgentGate}, Attention: &person{}, RunDir: dir, HasItem: true, Index: 1}
	if got, err := AnsweredPrompt(item); err != nil || got != "\nAn earlier run of this step asked a person these questions with ask_human, and they were answered. Do not ask them again: use these answers.\n\n- Question (text): An item's?\n  Answer: \"no\"\n" {
		t.Errorf("item 1: %q (%v)", got, err)
	}
	item.Index = 0
	if got, err := AnsweredPrompt(item); err != nil || got != "" {
		t.Errorf("item 0, never asked: %q (%v)", got, err)
	}
	noTool := &engine.Task{Step: &spec.Step{Name: "fix", Kind: spec.KindAgent}, RunDir: dir}
	if got, err := AnsweredPrompt(noTool); err != nil || got != "" {
		t.Errorf("a session without ask_human: %q (%v)", got, err)
	}
}

func TestAStepWithNoAnsweredQuestionGetsNoSection(t *testing.T) {
	dir := t.TempDir()
	tk := &engine.Task{Step: &spec.Step{Name: "fix", Kind: spec.KindAgent}, Attention: &person{}, RunDir: dir}
	if got, err := AnsweredPrompt(tk); err != nil || got != "" {
		t.Errorf("an empty run folder: %q (%v)", got, err)
	}
	writeSession(t, dir, askRecord{step: "fix", text: "Unanswered?", q: agentQ("1-1", "text")})
	if got, err := AnsweredPrompt(tk); err != nil || got != "" {
		t.Errorf("an unanswered question: %q (%v)", got, err)
	}
}
