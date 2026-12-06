package oprun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact/redacttest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// commandOperator is an operator of a live run in a fresh folder that asks
// a, with the run secret hidden, and the events it records.
func commandOperator(t *testing.T, a engine.Attention) (*Operator, *[]engine.OperatorEvent) {
	t.Helper()
	dir := t.TempDir()
	folder, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	hide := func(s string) string {
		return strings.ReplaceAll(s, redacttest.SecretValue, "[env."+redacttest.SecretName+"]")
	}
	folder.HideWith(hide)
	var mu sync.Mutex
	var events []engine.OperatorEvent
	o := blank(Config{Ask: a, Emit: func(ev engine.OperatorEvent) { mu.Lock(); events = append(events, ev); mu.Unlock() }})
	o.dir, o.cwd, o.folder, o.hide = dir, dir, folder, hide
	o.ctx, o.cancel = context.WithCancel(context.Background())
	o.asks, o.endAsks = context.WithCancel(o.ctx)
	t.Cleanup(o.cancel)
	return o, &events
}

func askFor(t *testing.T, o *Operator, command string) operator.Command {
	t.Helper()
	c, err := o.folder.WriteCommand(operator.Command{Turn: 1, Command: command, Cwd: o.cwd, Why: "to see the build"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func readCommand(t *testing.T, o *Operator, n int) operator.Command {
	t.Helper()
	c, err := o.folder.ReadCommand(n)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestACommandRunsOnlyOnAPersonsRun asks a person to run a command in each
// way they answer: decline runs nothing, run_edited runs their command and
// not the operator's, and run runs it, recording its exit code and its
// output with the run's secret hidden. Nothing has run when the person is
// asked.
func TestACommandRunsOnlyOnAPersonsRun(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		answer        engine.Answer
		state         string
		made, missing string
	}{
		{"decline", "touch ran", engine.Answer{Action: engine.CommandDecline}, operator.CommandDeclined, "", "ran"},
		{"run_edited", "touch original", engine.Answer{Action: engine.CommandRunEdited, Text: "touch edited"}, operator.CommandRan, "edited", "original"},
		{"run", "touch ran; printf 'out run-secret-%s\\n' value-123; exit 3", engine.Answer{Action: engine.CommandRun}, operator.CommandRan, "ran", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ranEarly := false
			var o *Operator
			a := &asker{answer: func(q engine.Question) (engine.Answer, error) {
				_, err := os.Stat(filepath.Join(o.cwd, "ran"))
				ranEarly = err == nil
				return tc.answer, nil
			}}
			o, events := commandOperator(t, a)
			c := askFor(t, o, tc.command)
			o.command("ci", nil, c.N)
			if ranEarly {
				t.Error("the command ran before a person answered")
			}
			q := a.questions()
			if len(q) != 1 || q[0].About != engine.AboutOperatorCommand || q[0].Step != "" || q[0].Command == nil || q[0].Command.Run != tc.command ||
				!strings.Contains(q[0].Ask, tc.command) || strings.Join(q[0].Choices, " ") != "run run_edited decline" {
				t.Fatalf("asked %+v", q)
			}
			got := readCommand(t, o, c.N)
			if got.State != tc.state {
				t.Errorf("the record %+v", got)
			}
			if _, err := os.Stat(filepath.Join(o.cwd, tc.made)); tc.made != "" && err != nil {
				t.Errorf("%s was not made: %v", tc.made, err)
			}
			if _, err := os.Stat(filepath.Join(o.cwd, tc.missing)); tc.missing != "" && err == nil {
				t.Errorf("%s was made", tc.missing)
			}
			if len(*events) != 2 || (*events)[0].Kind != engine.OperatorCommand {
				t.Errorf("events %+v", *events)
			}
			results := o.takeResults()
			if !strings.Contains(results, "Command 1") || o.takeResults() != "" {
				t.Errorf("the results for the next turn:\n%s", results)
			}
			if tc.name != "run" {
				return
			}
			out, err := os.ReadFile(o.folder.CommandOutputPath(c.N))
			if got.Exit == nil || *got.Exit != 3 || err != nil || !strings.Contains(string(out), "out [env.RUN_SECRET]") || strings.Contains(string(out), redacttest.SecretValue) {
				t.Errorf("exit %v, output %q, %v", got.Exit, out, err)
			}
			if !strings.Contains(results, "exit 3") || !strings.Contains(results, "operator.command_result") {
				t.Errorf("the results for the next turn:\n%s", results)
			}
		})
	}
}

// TestACommandsQuestionClosesWhenTheRunEnds asks a person who never
// answers, ends the run, and finds the command closed with nothing run.
func TestACommandsQuestionClosesWhenTheRunEnds(t *testing.T) {
	a := &asker{}
	o, _ := commandOperator(t, a)
	c := askFor(t, o, "touch ran")
	done := make(chan struct{})
	go func() {
		o.command("", nil, c.N)
		close(done)
	}()
	waitfor.WaitFor(t, "the question", func() bool { return len(a.questions()) == 1 })
	o.endAsks()
	<-done
	if got := readCommand(t, o, c.N); got.State != operator.CommandClosed || !strings.Contains(got.Closed, "run ended") {
		t.Errorf("the record %+v", got)
	}
	if _, err := os.Stat(filepath.Join(o.cwd, "ran")); err == nil {
		t.Error("the command ran")
	}
}

func TestACommandsAnswerIsOneOfItsChoices(t *testing.T) {
	for _, a := range []engine.Answer{{Action: engine.CommandRunEdited, Text: " "}, {Text: "ls"}, {Action: "retry"}} {
		var bad *engine.BadAnswer
		if err := checkCommandAnswer(a); !errors.As(err, &bad) {
			t.Errorf("%+v is taken", a)
		}
	}
	for _, a := range []engine.Answer{{Action: engine.CommandRun}, {Action: engine.CommandDecline}, {Action: engine.CommandRunEdited, Text: "ls"}} {
		if err := checkCommandAnswer(a); err != nil {
			t.Errorf("%+v: %v", a, err)
		}
	}
}
