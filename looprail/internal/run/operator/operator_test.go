package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
)

func open(t *testing.T) *Folder {
	t.Helper()
	f, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestOpenNeedsARunFolder(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing run folder opened")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(file); err == nil {
		t.Error("a file opened as a run folder")
	}
}

func TestLayout(t *testing.T) {
	run := t.TempDir()
	f, err := Open(run)
	if err != nil {
		t.Fatal(err)
	}
	script, _ := f.ScriptPath("count")
	scriptRun, _ := f.ScriptRunPath("count", 2)
	for got, want := range map[string]string{
		f.Root():           "operator",
		f.NotesPath():      "operator/notes.md",
		f.ReflectionPath(): "operator/reflection.md",
		f.AnswerPath(3):    "operator/answers/3.md",
		f.ProposalPath(1):  "operator/proposals/1.toml",
		script:             "operator/scripts/count.star",
		scriptRun:          "operator/scripts/count.2.json",
		f.TurnDir(4):       "operator/turns/4",
	} {
		if want := filepath.Join(run, filepath.FromSlash(want)); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestPathOutsideTheFolderIsRefused(t *testing.T) {
	f := open(t)
	for _, rel := range []string{"", ".", "..", "../state.json", "notes/../../state.json", "/etc/passwd"} {
		if p, err := f.Path(rel); !errors.Is(err, ErrEscapes) {
			t.Errorf("Path(%q) = %q, %v, want ErrEscapes", rel, p, err)
		}
	}
	for _, name := range []string{"", "../x", "a/b", ".hidden", "a.1"} {
		if _, err := f.ScriptPath(name); !errors.Is(err, ErrEscapes) {
			t.Errorf("ScriptPath(%q): %v, want ErrEscapes", name, err)
		}
		if _, err := f.WriteScript(name, "def main(input): return 1"); !errors.Is(err, ErrEscapes) {
			t.Errorf("WriteScript(%q): %v, want ErrEscapes", name, err)
		}
	}
	if p, err := f.Path("scripts/a.star"); err != nil || p != filepath.Join(f.Root(), "scripts", "a.star") {
		t.Errorf("Path(scripts/a.star) = %q, %v", p, err)
	}
}

func TestNotesRoundTrip(t *testing.T) {
	f := open(t)
	if notes, err := f.Notes(); err != nil || notes != nil {
		t.Fatalf("no notes.md: %v, %v", notes, err)
	}
	want := []Note{
		{Text: "The run started with issue 12."},
		{Step: "code", Text: "The coder changed two files.", Issues: []string{"A test was skipped.", "The log has a warning."}},
		{Step: "test", Text: "## Not a heading. Issues seen: none."},
		{Step: "run", Text: "A step named run.", Issues: []string{"- dashed"}},
	}
	for _, n := range want {
		if err := f.AppendNote(n); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.Notes()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notes %+v, want %+v", got, want)
	}
}

func TestNoteIsFoldedOntoOneParagraph(t *testing.T) {
	f := open(t)
	if err := f.AppendNote(Note{Step: "code\nx", Text: "one\n\ntwo", Issues: []string{"a\nb", " "}}); err != nil {
		t.Fatal(err)
	}
	got, err := f.Notes()
	want := []Note{{Step: "code x", Text: "one two", Issues: []string{"a b"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("notes %+v, %v, want %+v", got, err, want)
	}
	if err := f.AppendNote(Note{Step: "code", Text: " \n"}); err == nil {
		t.Error("a note with no text was written")
	}
}

func TestTitleIsSetReplacedAndCut(t *testing.T) {
	f := open(t)
	if got, err := f.Title(); err != nil || got != "" {
		t.Errorf("no title.txt reads %q, %v", got, err)
	}
	if _, err := f.WriteTitle("  \n "); err == nil {
		t.Error("an empty title was written")
	}
	if got, err := f.WriteTitle("  Fix flaky\n trail test "); err != nil || got != "Fix flaky trail test" {
		t.Errorf("WriteTitle = %q, %v", got, err)
	}
	if got, err := f.WriteTitle("Issue #123: named agents"); err != nil || got != "Issue #123: named agents" {
		t.Errorf("WriteTitle again = %q, %v", got, err)
	}
	if b, err := os.ReadFile(f.TitlePath()); err != nil || string(b) != "Issue #123: named agents\n" {
		t.Errorf("title.txt = %q, %v", b, err)
	}
	long, err := f.WriteTitle(strings.Repeat("é", TitleLimit+20))
	if err != nil || len([]rune(long)) != TitleLimit {
		t.Errorf("a long title is %d characters, %v", len([]rune(long)), err)
	}
	if got, err := f.Title(); err != nil || got != long {
		t.Errorf("Title = %q, %v", got, err)
	}
}

// TestTitleDropsControlCharacters gives a title the escape codes an
// untrusted input could carry, and reads back only its printable text, in
// what WriteTitle returns, in title.txt and in a title.txt written by hand.
func TestTitleDropsControlCharacters(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	got, err := f.WriteTitle("\x1b[2J\x1b[HFix\x07 flaky\x00\u009b31m test s3\x1bcret")
	if err != nil || got != "[2J[HFix flaky31m test [env.TOKEN]" {
		t.Errorf("WriteTitle = %q, %v", got, err)
	}
	if b, err := os.ReadFile(f.TitlePath()); err != nil || strings.ContainsFunc(string(b), func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		t.Errorf("title.txt = %q, %v", b, err)
	}
	if err := os.WriteFile(f.TitlePath(), []byte("\x1b]0;owned\x07Fix it\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Title(); err != nil || got != "]0;ownedFix it" {
		t.Errorf("Title = %q, %v", got, err)
	}
	if got := CleanTitle("a\x1b[31m\tb"); got != "a[31m b" {
		t.Errorf("CleanTitle = %q", got)
	}
}

func TestAnswersRoundTrip(t *testing.T) {
	f := open(t)
	for i, text := range []string{"The test needs a fixture.", "It is still running.\n"} {
		n, path, err := f.WriteAnswer(text)
		if err != nil {
			t.Fatal(err)
		}
		if n != i+1 || path != f.AnswerPath(n) {
			t.Errorf("answer %d at %s, want %d at %s", n, path, i+1, f.AnswerPath(i+1))
		}
		got, err := f.ReadAnswer(n)
		if err != nil || strings.TrimSuffix(got, "\n") != strings.TrimSuffix(text, "\n") {
			t.Errorf("answer %d = %q, %v, want %q", n, got, err, text)
		}
	}
}

func TestReflectionRoundTrip(t *testing.T) {
	f := open(t)
	for _, text := range []string{"# First\n", "# Second\n"} {
		path, err := f.WriteReflection(text)
		if err != nil || path != f.ReflectionPath() {
			t.Fatalf("reflection at %s, %v", path, err)
		}
		if got, err := f.ReadReflection(); err != nil || got != text {
			t.Errorf("reflection %q, %v, want %q", got, err, text)
		}
	}
}

func TestProposalsRoundTrip(t *testing.T) {
	f := open(t)
	want := []Proposal{
		{Kind: ProposalShell, Description: "Copy the fixture.", Commands: []string{"cp testdata/fixture.json .tmp/"}},
		{Kind: ProposalAgent, Description: "Fix the import.", Brief: "Add the missing import to main.go.\n"},
		{Kind: ProposalShell, Description: "Make and fill the folder.", Script: "set -e\nmkdir -p .tmp\ncp a .tmp/\n", Verify: []string{"test -f .tmp/a"},
			Reverts: "rm -r .tmp", Checked: []string{"a exists", "cp is on PATH"}},
	}
	for i, p := range want {
		n, err := f.WriteProposal(p)
		if err != nil {
			t.Fatal(err)
		}
		if n != i+1 {
			t.Errorf("proposal %d, want %d", n, i+1)
		}
		got, err := f.ReadProposal(n)
		if err != nil || !reflect.DeepEqual(got, p) {
			t.Errorf("proposal %d = %+v, %v, want %+v", n, got, err, p)
		}
	}
	if ns, err := f.Proposals(); err != nil || !slices.Equal(ns, []int{1, 2, 3}) {
		t.Errorf("proposals %v, %v", ns, err)
	}
}

func TestProposalIsChecked(t *testing.T) {
	f := open(t)
	for _, p := range []Proposal{
		{Kind: ProposalShell, Commands: []string{"true"}},
		{Kind: ProposalShell, Description: "d"},
		{Kind: ProposalShell, Description: "d", Commands: []string{"true"}, Brief: "b"},
		{Kind: ProposalAgent, Description: "d"},
		{Kind: ProposalAgent, Description: "d", Brief: "b", Commands: []string{"true"}},
		{Kind: ProposalShell, Description: "d", Commands: []string{"true"}, Script: "true"},
		{Kind: ProposalAgent, Description: "d", Brief: "b", Script: "true"},
		{Kind: ProposalAgent, Description: "d", Brief: "b", Verify: []string{"true"}},
		{Kind: "api", Description: "d", Brief: "b"},
	} {
		if _, err := f.WriteProposal(p); err == nil {
			t.Errorf("%+v was written", p)
		}
	}
	if ns, _ := f.Proposals(); len(ns) != 0 {
		t.Errorf("proposals %v after refusals", ns)
	}
}

func TestScriptsRoundTrip(t *testing.T) {
	f := open(t)
	source := "def main(input):\n    return len(input)\n"
	path, err := f.WriteScript("count", source)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := f.ScriptPath("count"); path != want {
		t.Errorf("script at %s, want %s", path, want)
	}
	if got, err := f.ReadScript("count"); err != nil || got != source {
		t.Errorf("script %q, %v", got, err)
	}
	if _, err := f.WriteScript("other_one", "def main(input): return 0"); err != nil {
		t.Fatal(err)
	}
	runs := []ScriptRun{
		{Input: json.RawMessage(`[1,2,3]`), Result: json.RawMessage(`3`)},
		{Input: json.RawMessage(`{"a":1}`), Error: "main: got dict, want list"},
	}
	for i, run := range runs {
		n, err := f.RecordScriptRun("count", run)
		if err != nil {
			t.Fatal(err)
		}
		if n != i+1 {
			t.Errorf("run %d, want %d", n, i+1)
		}
		got, err := f.ReadScriptRun("count", n)
		if err != nil || !reflect.DeepEqual(got, run) {
			t.Errorf("run %d = %+v, %v, want %+v", n, got, err, run)
		}
	}
	got, err := f.Scripts()
	want := []Script{{Name: "count", Runs: []int{1, 2}}, {Name: "other_one"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("scripts %+v, %v, want %+v", got, err, want)
	}
}

func TestScriptsWithNoFolder(t *testing.T) {
	if got, err := open(t).Scripts(); err != nil || got != nil {
		t.Errorf("scripts %v, %v", got, err)
	}
}

func TestTwoWritersGetDifferentNumbers(t *testing.T) {
	run := t.TempDir()
	const writers = 16
	numbers := make(chan int, writers*3)
	errs := make(chan error, writers*3)
	var wg sync.WaitGroup
	for range writers {
		f, err := Open(run)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			if n, _, err := f.WriteAnswer("a"); err != nil {
				errs <- err
			} else {
				numbers <- n
			}
			if n, err := f.WriteProposal(Proposal{Kind: ProposalShell, Description: "d", Commands: []string{"true"}}); err != nil {
				errs <- err
			} else {
				numbers <- 1000 + n
			}
			if turn, err := f.NewTurn(TurnNote); err != nil {
				errs <- err
			} else {
				numbers <- 2000 + turn.N
			}
		})
	}
	wg.Wait()
	close(numbers)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var got []int
	for n := range numbers {
		got = append(got, n)
	}
	slices.Sort(got)
	var want []int
	for _, base := range []int{0, 1000, 2000} {
		for n := 1; n <= writers; n++ {
			want = append(want, base+n)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("numbers %v, want %v", got, want)
	}
}

func TestAllocateMovesPastATakenNumber(t *testing.T) {
	dir := t.TempDir()
	var tried []string
	n, err := allocate(dir, numbered{suffix: ".md"}, func(path string) error {
		tried = append(tried, filepath.Base(path))
		if len(tried) < 3 {
			return os.ErrExist
		}
		return nil
	})
	if err != nil || n != 3 || !slices.Equal(tried, []string{"1.md", "2.md", "3.md"}) {
		t.Errorf("n %d, %v, tried %v", n, err, tried)
	}
}

func TestNumbersFollowTheHighest(t *testing.T) {
	f := open(t)
	dir := filepath.Join(f.Root(), answersDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"4.md", "07.md", "x.md", "9.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if n, _, err := f.WriteAnswer("a"); err != nil || n != 5 {
		t.Errorf("answer %d, %v, want 5", n, err)
	}
}

func TestCurrentTurnRoundTrip(t *testing.T) {
	f := open(t)
	if _, err := f.Current(""); !errors.Is(err, ErrNoTurn) {
		t.Errorf("no marker: %v, want ErrNoTurn", err)
	}
	for i, kind := range turnKinds {
		turn, err := f.NewTurn(kind)
		if err != nil {
			t.Fatal(err)
		}
		if turn.N != i+1 || turn.Kind != kind {
			t.Errorf("turn %+v, want %d %s", turn, i+1, kind)
		}
		if info, err := os.Stat(f.TurnDir(turn.N)); err != nil || !info.IsDir() {
			t.Errorf("turns/%d: %v", turn.N, err)
		}
		if err := f.SetCurrent("", turn); err != nil {
			t.Fatal(err)
		}
		if got, err := f.Current(""); err != nil || got != turn {
			t.Errorf("current %+v, %v, want %+v", got, err, turn)
		}
	}
	if _, err := f.NewTurn("nap"); err == nil {
		t.Error("a turn of an unknown kind was made")
	}
	if err := f.SetCurrent("", Turn{N: 99, Kind: TurnNote}); err == nil {
		t.Error("a turn never made was marked")
	}
}

// TestEachSessionHasItsOwnTurn marks a turn in each of two sessions and
// finds each reads its own, and a cleared one none, while the other stays.
func TestEachSessionHasItsOwnTurn(t *testing.T) {
	f := open(t)
	note, err := f.NewTurn(TurnNote)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := f.NewTurn(TurnInvestigation)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCurrent("1-1", note); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCurrent("1-2", inv); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Current("1-1"); err != nil || got != note {
		t.Errorf("session 1-1: %+v %v", got, err)
	}
	if got, err := f.Current("1-2"); err != nil || got != inv {
		t.Errorf("session 1-2: %+v %v", got, err)
	}
	if _, err := f.Current(""); !errors.Is(err, ErrNoTurn) {
		t.Errorf("the marker of no session: %v", err)
	}
	if err := f.ClearCurrent("1-1"); err != nil {
		t.Fatal(err)
	}
	if err := f.ClearCurrent("1-1"); err != nil {
		t.Errorf("clearing twice: %v", err)
	}
	if _, err := f.Current("1-1"); !errors.Is(err, ErrNoTurn) {
		t.Errorf("a cleared session: %v", err)
	}
	if got, err := f.Current("1-2"); err != nil || got != inv {
		t.Errorf("session 1-2 once 1-1 closed: %+v %v", got, err)
	}
	if err := f.SetCurrent("../x", note); err == nil {
		t.Error("a session id that leaves the turns folder was taken")
	}
}

func TestJournalReturnsOnlyNewEntries(t *testing.T) {
	f := open(t)
	turn, err := f.NewTurn(TurnInvestigation)
	if err != nil {
		t.Fatal(err)
	}
	j, err := f.Journal(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	if got, off, err := j.Since(0); err != nil || got != nil || off != 0 {
		t.Fatalf("no journal: %v, %d, %v", got, off, err)
	}
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	first := []Entry{
		{Kind: EntryNote, Time: at, Note: &Note{Step: "test", Text: "It failed.", Issues: []string{"No fixture."}}},
		{Kind: EntryScriptWritten, Time: at, Script: &ScriptEffect{Name: "count"}},
		{Kind: EntryScriptRun, Time: at, Script: &ScriptEffect{Name: "count", Run: 1}},
		{Kind: EntryAnswer, Time: at, Answer: &Recommendation{Choice: "retry", Feedback: "Copy it first.", Evidence: "log line 12"}},
	}
	second := []Entry{
		{Kind: EntryFixProposal, Time: at, Proposal: &FixProposal{N: 1}},
		{Kind: EntryAccessRequest, Time: at, Access: &AccessRequest{What: "the CI logs", Why: "the failure is only on CI"}},
		{Kind: EntryGiveUp, Time: at, GiveUp: &GiveUp{LookedAt: []string{"log"}, RuledOut: []string{"flake"}, WouldHelp: []string{"CI logs"}}},
		{Kind: EntryLoopChange, Time: at, LoopChange: &LoopChange{Diff: "-a\n+b\n", Reason: "faster"}},
		{Kind: EntryResponse, Time: at, Response: &Response{WhatHappened: "test failed", LikelyCause: "no fixture", HowSure: "sure", Answer: "fix", Feedback: "f", Fix: 1, WouldHelp: "none"}},
	}
	for _, e := range first {
		if err := j.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	got, off, err := j.Since(0)
	if err != nil || !reflect.DeepEqual(got, first) {
		t.Fatalf("first read %+v, %v", got, err)
	}
	if got, again, err := j.Since(off); err != nil || got != nil || again != off {
		t.Errorf("nothing new: %+v, %d, %v", got, again, err)
	}
	for _, e := range second {
		if err := j.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	got, off, err = j.Since(off)
	if err != nil || !reflect.DeepEqual(got, second) {
		t.Errorf("second read %+v, %v", got, err)
	}
	if info, err := os.Stat(j.Path()); err != nil || info.Size() != off {
		t.Errorf("offset %d, file %v, %v", off, info.Size(), err)
	}
}

func TestJournalLeavesAPartLine(t *testing.T) {
	f := open(t)
	turn, _ := f.NewTurn(TurnNote)
	j, err := f.Journal(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Append(Entry{Kind: EntryScriptWritten, Script: &ScriptEffect{Name: "a"}}); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(j.Path(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"kind":"no`); err != nil {
		t.Fatal(err)
	}
	file.Close()
	got, off, err := j.Since(0)
	if err != nil || len(got) != 1 || got[0].Time.IsZero() {
		t.Fatalf("read %+v, %v", got, err)
	}
	if info, _ := os.Stat(j.Path()); off >= info.Size() {
		t.Errorf("offset %d passed the part line", off)
	}
}

func TestJournalEntryIsChecked(t *testing.T) {
	f := open(t)
	turn, _ := f.NewTurn(TurnNote)
	j, _ := f.Journal(turn.N)
	for _, e := range []Entry{
		{Kind: EntryNote},
		{Kind: EntryResponse, Note: &Note{Text: "x"}},
		{Kind: "shell", Note: &Note{Text: "x"}},
	} {
		if err := j.Append(e); err == nil {
			t.Errorf("%+v was appended", e)
		}
	}
	if _, err := f.Journal(42); err == nil {
		t.Error("the journal of a turn never made opened")
	}
}

func TestToolServerIsGivenTheSecrets(t *testing.T) {
	got := ToolServer([]string{"/bin/looprail"}, "/runs/a", map[string]string{"B_TOKEN": "b", "A_TOKEN": "a"}, "")
	if got.Env["A_TOKEN"] != "a" || got.Env["B_TOKEN"] != "b" || got.Env[SecretsEnv] != "A_TOKEN,B_TOKEN" {
		t.Errorf("env %v", got.Env)
	}
	if !slices.Equal(SecretNames(got.Env[SecretsEnv]), []string{"A_TOKEN", "B_TOKEN"}) || SecretNames("") != nil {
		t.Errorf("names %v", SecretNames(got.Env[SecretsEnv]))
	}
	if got := ToolServer([]string{"/bin/looprail"}, "/runs/a", nil, ""); got.Env != nil {
		t.Errorf("env with no secrets %v", got.Env)
	}
	if got := ToolServer([]string{"/bin/looprail"}, "/runs/a", nil, "s1"); len(got.Env) != 1 || got.Env[SessionEnv] != "s1" {
		t.Errorf("env of session s1 %v", got.Env)
	}
}

// TestTheFolderHidesWhatItWrites writes a secret into each file the folder
// hides, and reads back [env.TOKEN] in its place.
func TestTheFolderHidesWhatItWrites(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	if err := f.AppendNote(Note{Step: "a", Text: "used s3cret", Issues: []string{"leaked s3cret"}}); err != nil {
		t.Fatal(err)
	}
	// The secret ends past the title's cap, so it is hidden before the cut.
	if _, err := f.WriteTitle(strings.Repeat("x", TitleLimit-3) + " s3cret"); err != nil {
		t.Fatal(err)
	}
	_, answer, err := f.WriteAnswer("the token is s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteReflection("the token is s3cret"); err != nil {
		t.Fatal(err)
	}
	n, err := f.WriteProposal(Proposal{Kind: ProposalShell, Description: "Use s3cret.", Commands: []string{"login s3cret"}})
	if err != nil {
		t.Fatal(err)
	}
	script, err := f.WriteScript("find", "def main(input):\n    return \"s3cret\"\n")
	if err != nil {
		t.Fatal(err)
	}
	run, err := f.RecordScriptRun("find", ScriptRun{Input: json.RawMessage(`{"token":"s3cret"}`), Result: json.RawMessage(`"s3cret"`), Error: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	record, _ := f.ScriptRunPath("find", run)
	turn, err := f.NewTurn(TurnInvestigation)
	if err != nil {
		t.Fatal(err)
	}
	j, err := f.Journal(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Entry{
		{Kind: EntryResponse, Response: &Response{WhatHappened: "s3cret", LikelyCause: "s3cret", HowSure: "s3cret", Feedback: "s3cret", WouldHelp: "s3cret"}},
		{Kind: EntryAnswer, Answer: &Recommendation{Choice: "retry", Feedback: "s3cret", Evidence: "s3cret"}},
		{Kind: EntryGiveUp, GiveUp: &GiveUp{LookedAt: []string{"s3cret"}, RuledOut: []string{"s3cret"}, WouldHelp: []string{"s3cret"}}},
		{Kind: EntryAccessRequest, Access: &AccessRequest{What: "s3cret", Why: "s3cret"}},
		{Kind: EntryLoopChange, LoopChange: &LoopChange{Diff: "s3cret", Reason: "s3cret"}},
		{Kind: EntryNote, Note: &Note{Text: "s3cret"}},
		{Kind: EntryTitle, Title: &Title{Text: "s3cret"}},
		{Kind: EntryProposedAnswer, Proposed: &ProposedAnswer{Value: "s3cret", Text: "s3cret", Evidence: "s3cret"}},
		{Kind: EntryProposedAnswer, Proposed: &ProposedAnswer{Value: map[string]any{"token": "s3cret", "keys": []string{"s3cret"}}}},
	} {
		if err := j.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{f.NotesPath(), answer, f.ReflectionPath(), f.ProposalPath(n), script, record, j.Path()} {
		b, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(b), "s3cret") || !strings.Contains(string(b), "[env.TOKEN]") {
			t.Errorf("%s: %q %v", filepath.Base(path), b, err)
		}
	}
	if b, err := os.ReadFile(f.TitlePath()); err != nil || strings.Contains(string(b), "s3c") || !strings.HasSuffix(string(b), " [e\n") {
		t.Errorf("title.txt: %q %v", b, err)
	}
}

// TestAQuestionIsWrittenHidden writes a choice and a form question with a
// secret in each field a reader sees, and finds [env.TOKEN] in its place.
func TestAQuestionIsWrittenHidden(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	schema := `{"type":"object","properties":{"token":{"type":"string","description":"%s"}}}`
	for _, tc := range []struct{ in, want askhuman.Request }{
		{
			in: askhuman.Request{Prompt: "Use s3cret?", Kind: askhuman.KindChoice, Default: "s3cret",
				Options:     []askhuman.Option{{ID: "s3cret", Label: "Use s3cret", Description: "Logs in with s3cret."}, {ID: "no"}},
				Attachments: []askhuman.Attachment{{Path: "a.txt", Label: "s3cret.txt"}}},
			want: askhuman.Request{Prompt: "Use [env.TOKEN]?", Kind: askhuman.KindChoice, Default: "[env.TOKEN]",
				Options:     []askhuman.Option{{ID: "[env.TOKEN]", Label: "Use [env.TOKEN]", Description: "Logs in with [env.TOKEN]."}, {ID: "no"}},
				Attachments: []askhuman.Attachment{{Path: "a.txt", Label: "[env.TOKEN].txt"}}},
		},
		{
			in: askhuman.Request{Prompt: "Which?", Kind: askhuman.KindForm, Schema: json.RawMessage(fmt.Sprintf(schema, "s3cret")),
				Default: map[string]any{"token": "s3cret"}},
			want: askhuman.Request{Prompt: "Which?", Kind: askhuman.KindForm, Schema: json.RawMessage(fmt.Sprintf(schema, "[env.TOKEN]")),
				Default: map[string]any{"token": "[env.TOKEN]"}},
		},
	} {
		turn, err := f.NewTurn(TurnProposal)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.WriteQuestion(turn.N, tc.in); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(f.TurnDir(turn.N), questionFile)); err != nil || strings.Contains(string(b), "s3cret") {
			t.Errorf("turn %d question.json: %s %v", turn.N, b, err)
		}
		if got, err := f.ReadQuestion(turn.N); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("turn %d question = %+v, %v, want %+v", turn.N, got, err, tc.want)
		}
	}
}

// TestAScriptRunStaysJSONWhenASecretIsHidden records a run whose input
// and result hold a secret in a string and as a bare number, and reads back
// valid JSON with the secret hidden in each.
func TestAScriptRunStaysJSONWhenASecretIsHidden(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "4242", "[env.PIN]") })
	n, err := f.RecordScriptRun("pin", ScriptRun{Input: json.RawMessage(`{"pin":"4242"}`), Result: json.RawMessage(`4242`)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.ReadScriptRun("pin", n)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Input) != `{"pin":"[env.PIN]"}` || string(got.Result) != `"[env.PIN]"` {
		t.Errorf("run %d = input %s, result %s", n, got.Input, got.Result)
	}
}

// TestAProposalThatQuotesASecretRunsAsSaved proposes a shell fix and an
// agent fix that quote a secret's value and its placeholder, and reads
// back commands and a brief that read it from the environment, with the
// description still hidden.
func TestAProposalThatQuotesASecretRunsAsSaved(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	for _, tc := range []struct{ in, want Proposal }{
		{
			in:   Proposal{Kind: ProposalShell, Description: "Log in with s3cret.", Commands: []string{"login --token s3cret", `curl -H "X: [env.API_KEY]" x`, "echo [env.]"}},
			want: Proposal{Kind: ProposalShell, Description: "Log in with [env.TOKEN].", Commands: []string{"login --token ${TOKEN}", `curl -H "X: ${API_KEY}" x`, "echo [env.]"}},
		},
		{
			in: Proposal{Kind: ProposalShell, Description: "d", Script: "login s3cret\necho [env.API_KEY]", Verify: []string{"check s3cret"},
				Reverts: "logout s3cret", Checked: []string{"s3cret works"}},
			want: Proposal{Kind: ProposalShell, Description: "d", Script: "login ${TOKEN}\necho ${API_KEY}", Verify: []string{"check ${TOKEN}"},
				Reverts: "logout [env.TOKEN]", Checked: []string{"[env.TOKEN] works"}},
		},
		{
			in:   Proposal{Kind: ProposalAgent, Description: "Use s3cret.", Brief: "Log in with s3cret."},
			want: Proposal{Kind: ProposalAgent, Description: "Use [env.TOKEN].", Brief: "Log in with ${TOKEN}."},
		},
		{
			in: Proposal{Kind: ProposalShell, Description: "d", Commands: []string{
				`curl -H 'Bearer s3cret' -d '[env.API_KEY]' x`,
				`curl -H "Bearer s3cret" x`,
				`echo it\'s s3cret`,
				`echo "it's s3cret"`,
				`echo 'it\' s3cret`,
				`echo 'open s3cret`,
			}, Verify: []string{`check 's3cret'`}},
			want: Proposal{Kind: ProposalShell, Description: "d", Commands: []string{
				`curl -H 'Bearer '"${TOKEN}"'' -d ''"${API_KEY}"'' x`,
				`curl -H "Bearer ${TOKEN}" x`,
				`echo it\'s ${TOKEN}`,
				`echo "it's ${TOKEN}"`,
				`echo 'it\' ${TOKEN}`,
				`echo 'open ${TOKEN}`,
			}, Verify: []string{`check ''"${TOKEN}"''`}},
		},
		{
			in:   Proposal{Kind: ProposalShell, Description: "d", Script: "login 's3cret'\necho 'it is' s3cret"},
			want: Proposal{Kind: ProposalShell, Description: "d", Script: "login ''\"${TOKEN}\"''\necho 'it is' ${TOKEN}"},
		},
	} {
		n, err := f.WriteProposal(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := f.ReadProposal(n); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("proposal %d = %+v, %v, want %+v", n, got, err, tc.want)
		}
	}
}

// TestAQuotedSecretExpands saves fix scripts with a secret in single
// quotes, after a comment or a heredoc that holds an apostrophe, and runs
// each with sh, which prints what the guide says it does: the secret's
// value, but the text ${TOKEN} from a quoted heredoc's body.
func TestAQuotedSecretExpands(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	for _, tc := range []struct{ script, want string }{
		{`printf '<%s>' 'Bearer s3cret'`, "<Bearer the value>"},
		{"# don't print it twice\nprintf '<%s>' 'tok=[env.TOKEN]'", "<tok=the value>"},
		{"# it's here\nprintf '<%s>' '[env.TOKEN]' # isn't it", "<the value>"},
		{"# it's\ncat <<EOF\nit's [env.TOKEN]\nEOF\nprintf '<%s>' '[env.TOKEN]'", "it's the value\n<the value>"},
		{"cat <<-'EOF' <<\"END\"\n\tit's [env.TOKEN]\n\tEOF\n'[env.TOKEN]'\nEND\nprintf '<%s>' '[env.TOKEN]'", "'${TOKEN}'\n<the value>"},
		{"sh <<'EOF'\nprintf '<%s>' \"[env.TOKEN]\"\nEOF", "<the value>"},
		{`printf '<%s>' "$#" 'a#b' "[env.TOKEN]"`, "<0><a#b><the value>"},
		{"n=3\nprintf '<%s>' $((1<<2)) $(( (1 << n) + $((1)) ))\nprintf '<%s>' 'it[env.TOKEN]\n'", "<4><9><itthe value\n>"},
	} {
		n, err := f.WriteProposal(Proposal{Kind: ProposalShell, Description: "d", Script: tc.script})
		if err != nil {
			t.Fatal(err)
		}
		p, err := f.ReadProposal(n)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", p.Script)
		cmd.Env = append(os.Environ(), "TOKEN=the value")
		out, err := cmd.Output()
		if err != nil || string(out) != tc.want {
			t.Errorf("%q printed %q, %v, want %q", p.Script, out, err, tc.want)
		}
	}
	// A $'…' string is closed and reopened as a $'…' string, so the shell
	// expands the secret in it, after an escaped \' too, and the escapes
	// after it still apply.
	n, err := f.WriteProposal(Proposal{Kind: ProposalShell, Description: "d", Commands: []string{`printf '<%s>' $'it\'s [env.TOKEN]\tb'`}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.ReadProposal(n)
	if err != nil {
		t.Fatal(err)
	}
	if want := `$'it\'s '"${TOKEN}"$'\tb'`; !strings.Contains(p.Commands[0], want) {
		t.Errorf("saved %q, want it to hold %q", p.Commands[0], want)
	}
	cmd := exec.Command("bash", "-c", p.Commands[0])
	cmd.Env = append(os.Environ(), "TOKEN=the value")
	if out, err := cmd.Output(); err != nil || string(out) != "<it's the value\tb>" {
		t.Errorf("%q printed %q, %v", p.Commands[0], out, err)
	}
	// In bash's (( … )), << is a shift too, not a heredoc that would hide
	// the quotes after it.
	if got, want := shellReferenced("(( x << 3 ))\necho '[env.TOKEN]'"), `'"${TOKEN}"'`; !strings.Contains(got, want) {
		t.Errorf("got %q, want it to hold %q", got, want)
	}
}

func TestToolServer(t *testing.T) {
	got := ToolServer([]string{"/bin/looprail"}, "/runs/a", nil, "")
	if got.Name != ToolsServerName || got.Command != "/bin/looprail" || !slices.Equal(got.Args, []string{ToolsCommand, "/runs/a"}) {
		t.Errorf("%+v", got)
	}
	self := []string{"/bin/test", "-test.run=x", "--"}
	got = ToolServer(self, "/runs/a", nil, "")
	if got.Command != "/bin/test" || !slices.Equal(got.Args, []string{"-test.run=x", "--", ToolsCommand, "/runs/a"}) {
		t.Errorf("%+v", got)
	}
	if !slices.Equal(self, []string{"/bin/test", "-test.run=x", "--"}) {
		t.Errorf("self changed: %v", self)
	}
}
