package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// runInAnother starts looprail run --std on the looprail text in another process,
// and writes nothing to its stdin, which stays open until the test ends. It
// returns the run folder, its stdout, and a wait for its exit.
func runInAnother(t *testing.T, text string) (dir string, stdout *lockedBuffer, wait func() error) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "run")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "run", "--std", "--dir", dir, writeLooprail(t, text))
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	stdout, wait = startAnother(t, cmd)
	return dir, stdout, wait
}

// runInAnotherAt starts looprail run --std on the looprail file path in
// another process, as runInAnother does, in the run folder dir and the
// working folder cwd. The process is looprail through TestLooprailProcess,
// so the test binary a harness of the run starts is the test binary again,
// not the command line.
func runInAnotherAt(t *testing.T, dir, cwd, path string) (stdout *lockedBuffer, wait func() error) {
	t.Helper()
	argv := append(selfCommand(t), "run", "--std", "--dir", dir, path)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = cwd
	return startAnother(t, cmd)
}

// startAnother starts cmd, a looprail run, with its stdin open until the
// test ends, and returns its stdout and a wait for its exit.
func startAnother(t *testing.T, cmd *exec.Cmd) (stdout *lockedBuffer, wait func() error) {
	t.Helper()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	return startAnotherWith(t, cmd, stdin)
}

// startAnotherWith is startAnother with stdin, cmd's stdin pipe, which the
// caller may write replies to.
func startAnotherWith(t *testing.T, cmd *exec.Cmd, stdin io.WriteCloser) (stdout *lockedBuffer, wait func() error) {
	t.Helper()
	stdout = &lockedBuffer{}
	var stderr lockedBuffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var exit error
	go func() { exit = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		stdin.Close()
		cmd.Process.Kill()
		<-done
		if t.Failed() {
			t.Logf("stderr of the run: %s", stderr.String())
		}
	})
	return stdout, func() error {
		t.Helper()
		select {
		case <-done:
			return exit
		case <-time.After(30 * time.Second):
			t.Fatal("the run did not end")
		}
		return nil
	}
}

// waitOpen waits until n questions of the run in dir are open.
func waitOpen(t *testing.T, dir string, n int) []rundir.Question {
	t.Helper()
	var open []rundir.Question
	waitfor.WaitFor(t, fmt.Sprintf("%d open questions", n), func() bool {
		act, err := rundir.ReadActivity(dir)
		open = act.Open
		return err == nil && len(open) == n
	})
	return open
}

// cli runs a looprail command in this process, as a second process would.
func cli(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Run(context.Background(), args, nil, &out, &errb)
	return code, out.String(), errb.String()
}

func TestAnswerRetriesAStepOfAStdRun(t *testing.T) {
	work := t.TempDir()
	dir, stdout, wait := runInAnother(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "flaky"

[[step.ci]]
kind = "shell"
description = "Fails the first time."
run = ["if [ -f %[1]s/tried ]; then touch %[1]s/passed; else touch %[1]s/tried; echo FAIL TestLogin; exit 1; fi"]
`, work))
	q := waitOpen(t, dir, 1)[0]

	code, out, errOut := cli("status", dir)
	if code != 0 {
		t.Fatalf("status exit %d: %s", code, errOut)
	}
	for _, want := range []string{"Waiting on you:", "question " + q.ID + ", step ci", "choices: retry, skip, stop", "error: run[0]", "looprail runs answer " + dir + " --id " + q.ID + " <retry | skip | stop>"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in status:\n%s", want, out)
		}
	}
	code, out, errOut = cli("status", "--json", dir)
	var report struct {
		Waiting []rundir.Question `json:"waiting"`
	}
	if err := json.Unmarshal([]byte(out), &report); code != 0 || err != nil || len(report.Waiting) != 1 || report.Waiting[0].ID != q.ID || report.Waiting[0].WaitingOn != rundir.WaitingOnHuman {
		t.Errorf("status --json: exit %d %v %+v %s", code, err, report, errOut)
	}

	if code, _, errOut := cli("answer", dir, "investigate"); code != 1 || !strings.Contains(errOut, "retry, skip, stop") {
		t.Errorf("an action not offered: exit %d, %s", code, errOut)
	}
	if code, _, errOut := cli("answer", "--id", "9-9", dir, "retry"); code != 1 || !strings.Contains(errOut, "9-9 is not open") || !strings.Contains(errOut, q.ID) {
		t.Errorf("an unknown id: exit %d, %s", code, errOut)
	}
	if code, _, errOut := cli("answer", dir); code != 2 || !strings.Contains(errOut, "usage") {
		t.Errorf("no action: exit %d, %s", code, errOut)
	}
	if exists(filepath.Join(work, "passed")) {
		t.Fatal("ci ran again before any answer")
	}

	code, out, errOut = cli("answer", dir, "retry")
	if code != 0 || !strings.Contains(out, "answered question "+q.ID+" of step ci with retry") {
		t.Fatalf("answer retry: exit %d, %s %s", code, out, errOut)
	}
	if err := wait(); err != nil {
		t.Fatalf("the run: %v\nstdout: %s", err, stdout.String())
	}
	if !exists(filepath.Join(work, "passed")) {
		t.Error("ci did not run again")
	}
	if strings.Contains(stdout.String(), `"event":"error"`) {
		t.Errorf("the run reported an error on stdout: %s", stdout.String())
	}

	if code, _, errOut := cli("answer", dir, "retry"); code != 1 || !strings.Contains(errOut, "is not running") {
		t.Errorf("an answer to an ended run: exit %d, %s", code, errOut)
	}
	if code, out, _ := cli("status", dir); code != 0 || strings.Contains(out, "Waiting on you") {
		t.Errorf("status of the ended run: exit %d\n%s", code, out)
	}
}

func TestAnswerAQuestionOfANestedLooprail(t *testing.T) {
	files, work := t.TempDir(), t.TempDir()
	inner := filepath.Join(files, "inner.toml")
	writeFile(t, inner, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "inner"

[[step.unblocked]]
kind = "shell"
description = "Fails the first time."
run = ["if [ -f %[1]s/tried ]; then touch %[1]s/passed; else touch %[1]s/tried; exit 1; fi"]
`, work))
	middle := filepath.Join(files, "middle.toml")
	writeFile(t, middle, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "middle"

[[step.implement]]
kind = "looprail"
description = "Runs the inner looprail."
looprail = %q
`, relative(t, inner)))
	dir, stdout, wait := runInAnother(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "outer"

[[step.list]]
kind = "shell"
description = "Lists."
run = ["""echo '{"names":["a"]}' > $LOOPRAIL_OUTPUTS"""]

[step.list.outputs]
names = { description = "The names.", schema = { type = "array" } }

[[step.code]]
kind = "looprail"
description = "Runs the middle looprail for each name."
looprail = %q
for_each = "{{ steps.list.outputs.names }}"
needs = ["list"]
`, relative(t, middle)))

	var q rundir.Question
	waitfor.WaitFor(t, "the nested question", func() bool {
		act, err := rundir.ReadNestedActivity(dir)
		if err != nil || len(act.Open) != 1 {
			return false
		}
		q = act.Open[0]
		return true
	})
	if q.Step != "code[0]/implement/unblocked" || !strings.HasPrefix(q.ID, "code[0]/implement/") {
		t.Fatalf("the nested question is %s of step %s", q.ID, q.Step)
	}
	code, out, errOut := cli("status", dir)
	if code != 0 {
		t.Fatalf("status exit %d: %s", code, errOut)
	}
	for _, want := range []string{"Waiting on you:", "question " + q.ID + ", step code[0]/implement/unblocked", "choices: retry, skip, stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in status:\n%s", want, out)
		}
	}

	code, out, errOut = cli("answer", dir, "retry")
	if code != 0 || !strings.Contains(out, "answered question "+q.ID+" of step code[0]/implement/unblocked with retry") {
		t.Fatalf("answer retry: exit %d, %s %s", code, out, errOut)
	}
	if err := wait(); err != nil {
		t.Fatalf("the run: %v\nstdout: %s", err, stdout.String())
	}
	if !exists(filepath.Join(work, "passed")) {
		t.Error("unblocked did not run again")
	}
}

func TestAnswerNeedsAnIDWhenTwoWait(t *testing.T) {
	dir, _, wait := runInAnother(t, `
[metadata]
spec_version = "1.0.0"
name = "two"

[[step.a]]
kind = "shell"
description = "Fails."
run = ["exit 1"]

[[step.b]]
kind = "shell"
description = "Fails too."
run = ["exit 1"]
`)
	open := waitOpen(t, dir, 2)
	code, _, errOut := cli("answer", dir, "skip")
	if code != 1 || !strings.Contains(errOut, "2 questions wait") || !strings.Contains(errOut, "--id") {
		t.Errorf("two open and no --id: exit %d, %s", code, errOut)
	}
	for _, q := range open {
		if !strings.Contains(errOut, q.ID+"  step "+q.Step) {
			t.Errorf("the list does not name %s: %s", q.ID, errOut)
		}
	}
	for _, q := range open {
		if code, out, errOut := cli("answer", "--id", q.ID, dir, "skip"); code != 0 {
			t.Fatalf("answer %s: exit %d, %s %s", q.ID, code, out, errOut)
		}
	}
	if err := wait(); err != nil {
		t.Errorf("the run: %v", err)
	}
}

// answer with no answer, by its name or its old one, prints a usage line
// that names every way to give one: an action, --text, --value and --file.
func TestAnswerUsageNamesTextAndFile(t *testing.T) {
	want := "looprail: usage: looprail runs answer [flags] <run folder | run id> (<action> [text] | --text <text> | --value <json>) [--file <path>]...\n"
	for _, args := range [][]string{{"runs", "answer"}, {"runs", "answer", "1-1"}, {"answer"}} {
		if code, out, errOut := cli(args...); code != 2 || out != "" || errOut != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want %q", args, code, out, errOut, want)
		}
	}
}

func TestHelpDescribesAnswer(t *testing.T) {
	code, out, _ := cli("help", "runs", "answer")
	for _, want := range []string{"looprail runs answer", "--id", "--text", "--project", "--value", "--file", "decline", "multi_choice or form"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("help runs answer: exit %d, no %q in:\n%s", code, want, out)
		}
	}
	code, out, _ = cli("help", "--json", "runs", "answer")
	var got struct {
		Commands []struct {
			Name      string `json:"name"`
			Arguments []struct {
				Name     string `json:"name"`
				Required bool   `json:"required"`
			} `json:"arguments"`
			ExitCodes []struct {
				Code int `json:"code"`
			} `json:"exit_codes"`
		} `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || len(got.Commands) != 1 {
		t.Fatalf("help --json runs answer: exit %d, %v\n%s", code, err, out)
	}
	c := got.Commands[0]
	if c.Name != "runs answer" || len(c.Arguments) != 3 || c.Arguments[0].Name != "run" || !c.Arguments[0].Required {
		t.Errorf("arguments: %+v", c)
	}
	var codes []int
	for _, e := range c.ExitCodes {
		codes = append(codes, e.Code)
	}
	if fmt.Sprint(codes) != "[0 1 2]" {
		t.Errorf("exit codes %v", codes)
	}
}

// An agent's question takes decline, its kind's action and a value or
// files, and a refusal names its kind; any other question takes no value.
func TestAnswerChecksAnAgentsQuestion(t *testing.T) {
	agent := func(kind string, choices ...string) rundir.Question {
		return rundir.Question{ID: "q2", Step: "code", Source: engine.SourceAgent, Kind: kind, Choices: choices}
	}
	failover := rundir.Question{ID: "q1", Step: "ci", Choices: []string{"retry", "stop"}}
	for _, tc := range []struct {
		q    rundir.Question
		a    answerRequest
		want string
	}{
		{agent(engine.QuestionChoice, "api", "ui"), answerRequest{Action: "api"}, ""},
		{agent(engine.QuestionConfirm, "yes", "no"), answerRequest{Action: "no"}, ""},
		{agent(engine.QuestionForm), answerRequest{Action: "decline"}, ""},
		{agent(engine.QuestionForm), answerRequest{HasValue: true, Value: map[string]any{"n": 1.0}}, ""},
		{agent(engine.QuestionMultiChoice), answerRequest{HasValue: true, Value: []any{"a"}, Files: []string{"f"}}, ""},
		{agent(engine.QuestionChoice, "api", "ui"), answerRequest{Action: "web"}, `choice question q2 does not offer "web": choose one of api, ui, or decline`},
		{agent(engine.QuestionForm), answerRequest{Action: "x", Text: "y"}, "form question q2 offers no action but decline: answer it with --value and a JSON object of its fields"},
		{failover, answerRequest{Action: "decline"}, `question q1 does not offer "decline": choose one of retry, stop`},
		{failover, answerRequest{HasValue: true, Value: "retry"}, "question q1 is not a step's agent's question or a human step's typed one, and takes no --value or --file"},
		{agent(engine.QuestionForm), answerRequest{HasValue: true}, "--value null gives no answer; give a value, --text or an action"},
	} {
		a := tc.a
		got := checkAnswer(tc.q, &a)
		if tc.want == "" && got != "" || tc.want != "" && !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s %+v: %q, want %q", tc.q.Kind, tc.a, got, tc.want)
		}
	}
	// A multi_choice question's ids as the action are its text.
	a := answerRequest{Action: "api,ui"}
	if got := checkAnswer(agent(engine.QuestionMultiChoice), &a); got != "" || a.Action != "" || a.Text != "api,ui" {
		t.Errorf("ids as the action: %q %+v", got, a)
	}
}

// The reply carries the value, a note and the stored files, and the files
// go to the question's folder in the run folder.
func TestAnswerSendsAValueAndFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "scope.md")
	os.WriteFile(src, []byte("scope"), 0o644)
	files, err := storeAnswerFiles(dir, "q2", []string{src})
	if err != nil || len(files) != 1 || files[0] != filepath.Join(dir, "questions", "q2", "scope.md") {
		t.Fatalf("stored %v, %v", files, err)
	}
	if _, err := storeAnswerFiles(dir, "q2", []string{dir}); err == nil {
		t.Error("a folder was stored")
	}
	a := answerRequest{HasValue: true, Value: []any{"api"}, Text: "only the API", Files: []string{src}}
	got := answerReply("r1", "q2", a, files)
	want := map[string]any{"id": "r1", "answer": "q2", "values": []any{"api"}, "text": "only the API", "files": files}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("reply %v, want %v", got, want)
	}
	if got := answerText(a); got != `the value ["api"] and the text "only the API" and 1 file` {
		t.Errorf("answer text %q", got)
	}
	if r := answerReply("r2", "q2", answerRequest{Action: "decline"}, nil); r["action"] != "decline" || r["text"] != nil {
		t.Errorf("decline: %v", r)
	}
	if code, _, errOut := cli("answer", "--value", "{nope", dir); code != 1 || !strings.Contains(errOut, "--value is not JSON") {
		t.Errorf("a value that is not JSON: exit %d, %s", code, errOut)
	}
	if code, _, errOut := cli("answer", "--value", "true", dir, "yes"); code != 2 || !strings.Contains(errOut, "usage") {
		t.Errorf("a value and an action: exit %d, %s", code, errOut)
	}
}

// repliesOf are the replies appended to the run in dir by mode, decoded.
func repliesOf(t *testing.T, dir, mode string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for line := range bytes.Lines(b) {
		var r map[string]any
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("a reply line %q: %v", line, err)
		}
		if from, _ := r["from"].(map[string]any); from["mode"] == mode {
			out = append(out, r)
		}
	}
	return out
}

// TestAnswerGoesToTheRepliesOfARunner answers a run --std, which a runner
// runs, and checks the answer went to its replies.jsonl with an id of its
// own, and the run sent the closed event that names it. A SIGUSR1 sent to
// the runner first does not end it.
func TestAnswerGoesToTheRepliesOfARunner(t *testing.T) {
	work := t.TempDir()
	dir, stdout, wait := runInAnother(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "flaky"

[[step.ci]]
kind = "shell"
description = "Fails the first time."
run = ["if [ -f %[1]s/tried ]; then touch %[1]s/passed; else touch %[1]s/tried; exit 1; fi"]
`, work))
	q := waitOpen(t, dir, 1)[0]
	if !rundir.RunnerRuns(dir) {
		t.Fatal("run --std is not run by a runner")
	}
	// An older looprail sent SIGUSR1 to ask a run for a control: the runner
	// ignores it, and the run goes on to take the answer below.
	pid, err := rundir.Owner(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
		t.Fatal(err)
	}

	stale := rundir.Question{ID: "1-9", Step: "gone"}
	if err := sendAnswer(t.Context(), dir, stale, answerRequest{ID: stale.ID, Action: "retry"}); err == nil || err.Error() != "the run refused the answer: question 1-9 is not open" {
		t.Errorf("an answer to a question no longer open: %v", err)
	}

	code, out, errOut := cli("answer", dir, "retry")
	if code != 0 || !strings.Contains(out, "answered question "+q.ID+" of step ci with retry") {
		t.Fatalf("answer retry: exit %d, %s %s", code, out, errOut)
	}
	replies := repliesOf(t, dir, replyMode)
	if len(replies) != 1 || replies[0]["answer"] != "q1" || replies[0]["action"] != "retry" {
		t.Fatalf("the replies of answer: %v", replies)
	}
	id, _ := replies[0]["id"].(string)
	if id == "" {
		t.Fatalf("the answer carries no id: %v", replies[0])
	}
	closed := fmt.Sprintf(`{"event":"closed","id":"q1","reply":%q}`, id)
	waitfor.WaitFor(t, "the closed event on stdout", func() bool { return strings.Contains(stdout.String(), closed) })
	if err := wait(); err != nil {
		t.Fatalf("the run: %v\nstdout: %s", err, stdout.String())
	}
	if !exists(filepath.Join(work, "passed")) {
		t.Error("ci did not run again")
	}
	if strings.Contains(stdout.String(), `"event":"error"`) {
		t.Errorf("the run reported an error: %s", stdout.String())
	}
}

// A human step's typed question takes a value or its kind's action, and
// the text stop; it takes no files, no decline and no text beside its
// answer.
func TestAnswerChecksAStepsTypedQuestion(t *testing.T) {
	step := func(kind string, choices ...string) rundir.Question {
		return rundir.Question{ID: "q3", Step: "pick", Kind: kind, Choices: choices}
	}
	for _, tc := range []struct {
		q    rundir.Question
		a    answerRequest
		want string
	}{
		{step(engine.QuestionMultiChoice), answerRequest{HasValue: true, Value: []any{"1412"}}, ""},
		{step(engine.QuestionConfirm, "yes", "no"), answerRequest{Action: "yes"}, ""},
		{step(engine.QuestionConfirm, "yes", "no"), answerRequest{Text: "stop"}, ""},
		{step(engine.QuestionMultiChoice), answerRequest{HasValue: true, Value: []any{"1412"}, Files: []string{"f"}}, "multi_choice question q3 is a human step's and takes no --file"},
		{step(engine.QuestionMultiChoice), answerRequest{HasValue: true, Value: []any{"1412"}, Text: "only if time allows"}, "multi_choice question q3 is a human step's and takes its answer alone"},
		{step(engine.QuestionConfirm, "yes", "no"), answerRequest{Action: "decline"}, `confirm question q3 does not offer "decline": choose one of yes, no`},
		{step(engine.QuestionConfirm, "yes", "no"), answerRequest{Action: "yes", Text: "sure"}, "confirm question q3 is a human step's and takes its answer alone"},
	} {
		a := tc.a
		got := checkAnswer(tc.q, &a)
		if tc.want == "" && got != "" || tc.want != "" && !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s %+v: %q, want %q", tc.q.Kind, tc.a, got, tc.want)
		}
	}
}
