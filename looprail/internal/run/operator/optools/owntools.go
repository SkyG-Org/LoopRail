package optools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type notesWriteIn struct {
	Step   string   `json:"step,omitempty" jsonschema:"The step the note is on, as run_status names it; none for a note on the run as a whole."`
	Text   string   `json:"text" jsonschema:"One short paragraph on what happened."`
	Issues []string `json:"issues,omitempty" jsonschema:"The issues seen, one line each; none when there were none."`
}

type notesTitleIn struct {
	Title string `json:"title" jsonschema:"A few words on what this run is doing, drawn from its inputs, on one line."`
	Step  string `json:"step,omitempty" jsonschema:"A for_each item's run of a looprail step to title instead of the run, as <step>[<item>], or run-waves[0]/single-ticket[2] in a looprail step's run, as run_status names its steps; none for the run itself."`
}

type scriptWriteIn struct {
	Name   string `json:"name" jsonschema:"The script's name: letters, digits, - and _, saved as operator/scripts/<name>.star."`
	Source string `json:"source" jsonschema:"The Starlark source. It defines def main(input): and returns a JSON-shaped value; it sees only the language's built-ins, so no file, network or clock."`
}

type scriptRunIn struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
}

func (s *Server) ownTools() []tool {
	return []tool{
		{"notes.read", typed(s.notesRead),
			"The notes the operator wrote so far on the run and its steps, oldest first, a page at a time."},
		{"notes.write", typed(s.notesWrite),
			"Append a note to operator/notes.md: one short paragraph on a step, or on the run when no step is named, and the issues seen. Status shows it on the step's line."},
		{"notes.title", typed(s.notesTitle),
			"Set the run's title to a few words on what this run is doing, drawn from its inputs, as \"Fix flaky trail test\": one line of at most 80 characters, written to operator/title.txt and shown above the looprail's name. With step, it titles that for_each item's run of a looprail step instead, as \"#1563\" or \"wave 3\", in that run's operator/title.txt: the title is the run's name wherever its parent shows it, as single-ticket[#1563] in place of single-ticket[2]. Setting it again replaces it. While a title a person set stands, it writes nothing and answers with theirs."},
		{"script.write", typed(s.scriptWrite),
			"Validate a Starlark script and, when it is valid, save it as operator/scripts/<name>.star, replacing one of that name, with the run's secrets hidden as [env.NAME]. A script that is not valid is not saved: its problems come back with line and column. A script may use [env.NAME] for a run's secret inside a string literal, as \"[env.NAME]\" but not a raw r\"...\" one: script.run runs it with the real value, escaped for the literal. The saved file, its run records and the results hide the whole secret only: a part of it or a value computed from it, such as a slice, a prefix or its characters, is kept as it is, so never print or return one."},
		{"script.run", (*Server).addScriptRun,
			"Run a saved script's main(input) with a JSON input, within 2 seconds, 10 million steps, 1 MiB of output and 64 KiB of prints. It returns the value, the printed lines and the step count, or the error, naming the limit when one ended it, with empty_secrets naming each secret the script used that is empty or unset, so it ran without it, and records the input and result as operator/scripts/<name>.<n>.json."},
		{"script.list", typed(s.scriptList),
			"The saved scripts and the numbers of their recorded runs."},
	}
}

type notesOut struct {
	Notes []operator.Note `json:"notes"`
	Total int             `json:"total"`
	Next  int             `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

func (s *Server) notesRead(_ context.Context, in pageIn) (any, error) {
	notes, err := s.folder.Notes()
	if err != nil {
		return nil, err
	}
	page, next, more, err := pageItems(notes, in.Offset, in.Limit, Name("notes.read"), "notes", func(_ int, n operator.Note) operator.Note {
		n.Text = text.ClipBytes(n.Text, maxTextBytes, text.CutBytes)
		issues := make([]string, len(n.Issues))
		for i, issue := range n.Issues {
			issues[i] = text.ClipBytes(issue, maxLineBytes, text.CutBytes)
		}
		n.Issues = issues
		return n
	})
	if err != nil {
		return nil, err
	}
	return notesOut{Notes: page, Total: len(notes), Next: next, More: more}, nil
}

type done struct {
	Done string `json:"done"`
	Path string `json:"path,omitempty"`
}

func (s *Server) notesWrite(_ context.Context, in notesWriteIn) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, err := s.turn()
	if err != nil {
		return nil, err
	}
	note := operator.Note{Step: in.Step, Text: in.Text, Issues: in.Issues}
	if err := s.folder.AppendNote(note); err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryNote, Note: &note}); err != nil {
		return nil, err
	}
	return done{Done: "the note was added", Path: "operator/notes.md"}, nil
}

type titleOut struct {
	Title string `json:"title"`
	Path  string `json:"path,omitempty"`
	// Done says why no title was written: a person set the run's title,
	// which Title holds.
	Done string `json:"done,omitempty"`
}

// notesTitle sets the run's title, or with a step the title of that
// for_each item's run, unless a person's stands, which it leaves alone and
// answers with.
func (s *Server) notesTitle(_ context.Context, in notesTitleIn) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, err := s.turn()
	if err != nil {
		return nil, err
	}
	dir, folder := s.runDir, s.folder
	if in.Step != "" {
		if dir, err = rundir.NestedRun(s.runDir, in.Step); err != nil {
			return nil, err
		}
		if folder, err = s.folder.Nested(dir); err != nil {
			return nil, err
		}
	}
	person, err := rundir.PersonTitle(dir)
	if err != nil {
		return nil, err
	}
	if person != "" {
		return titleOut{Title: person, Done: "a person set the run's title, so nothing was written: leave the title alone while theirs stands"}, nil
	}
	title, err := folder.WriteTitle(in.Title)
	if err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryTitle, Title: &operator.Title{Text: title, Run: in.Step}}); err != nil {
		return nil, err
	}
	path, err := filepath.Rel(s.runDir, folder.TitlePath())
	if err != nil {
		return nil, err
	}
	return titleOut{Title: title, Path: filepath.ToSlash(path)}, nil
}

type problem struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type scriptWriteOut struct {
	Valid    bool      `json:"valid"`
	Path     string    `json:"path,omitempty"`
	Problems []problem `json:"problems,omitempty"`
}

func scriptFile(name string) string { return name + ".star" }

func (s *Server) scriptWrite(_ context.Context, in scriptWriteIn) (any, error) {
	if _, err := s.folder.ScriptPath(in.Name); err != nil {
		return nil, err
	}
	if err := scripting.Validate(scriptFile(in.Name), []byte(in.Source)); err != nil {
		var se *scripting.Error
		if !errors.As(err, &se) {
			return nil, err
		}
		out := scriptWriteOut{Problems: []problem{}}
		for _, d := range se.Diagnostics {
			out.Problems = append(out.Problems, problem{Line: d.Pos.Line, Column: d.Pos.Col, Code: d.Code, Message: d.Msg})
		}
		return out, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, err := s.turn()
	if err != nil {
		return nil, err
	}
	if _, err := s.folder.WriteScript(in.Name, in.Source); err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryScriptWritten, Script: &operator.ScriptEffect{Name: in.Name}}); err != nil {
		return nil, err
	}
	return scriptWriteOut{Valid: true, Path: "operator/scripts/" + scriptFile(in.Name)}, nil
}

// scriptRunSchema is script.run's input: input is any JSON value, kept as
// its text so a whole number stays one.
var scriptRunSchema = &jsonschema.Schema{
	Type: "object",
	Properties: map[string]*jsonschema.Schema{
		"name":  {Type: "string", Description: "The name of a script script_write saved."},
		"input": {Description: "Any JSON value: the one argument of main. null by default."},
	},
	Required: []string{"name"},
}

func (s *Server) addScriptRun(m *mcp.Server, name, desc string) {
	mcp.AddTool(m, &mcp.Tool{Name: name, Description: desc, InputSchema: scriptRunSchema}, adapt(s, name, s.scriptRun))
}

type scriptError struct {
	Kind    string `json:"kind"`
	Limit   string `json:"limit,omitempty"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

type scriptRunOut struct {
	Run    int      `json:"run"`
	Value  any      `json:"value,omitempty"`
	Prints []string `json:"prints,omitempty"`
	// PrintsLeftOut is how many printed lines the result leaves out, those
	// past scriptPrintsBytes.
	PrintsLeftOut int          `json:"prints_left_out,omitempty"`
	Steps         uint64       `json:"steps,omitempty"`
	Error         *scriptError `json:"error,omitempty"`
	Record        string       `json:"record"`
	// EmptySecrets names, once each, the secrets the script used whose
	// value is empty or unset, and Warning says it ran without them.
	EmptySecrets []string `json:"empty_secrets,omitempty"`
	Warning      string   `json:"warning,omitempty"`
}

// The most of a script run's value and of its printed lines a result
// holds.
const (
	scriptValueBytes  = 32 << 10
	scriptPrintsBytes = 16 << 10
)

func (s *Server) scriptRun(ctx context.Context, in scriptRunIn) (any, error) {
	src, err := s.folder.ReadScript(in.Name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("there is no script %q: save it with %s first", in.Name, Name("script.write"))
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, j, err := s.turn()
	if err != nil {
		return nil, err
	}
	input := in.Input
	if len(input) == 0 {
		input = json.RawMessage("null")
	}
	src, empty := operator.WithSecrets(src, s.secrets, os.Getenv)
	script, err := scripting.Compile(scriptFile(in.Name), []byte(src))
	var res *scripting.Result
	if err == nil {
		res, err = script.RunJSON(ctx, input, s.scriptOpts...)
	}
	run := operator.ScriptRun{Input: input}
	out := scriptRunOut{EmptySecrets: empty}
	if len(empty) > 0 {
		out.Warning = "the script ran without the secrets in empty_secrets: each is empty or unset in the run's environment, so its [env.NAME] became an empty string"
	}
	if err != nil {
		var se *scripting.Error
		if !errors.As(err, &se) {
			return nil, err
		}
		run.Error = se.Error()
		out.Error = &scriptError{Kind: se.Kind.String(), Limit: se.Limit, Message: se.Error(), Line: se.Pos.Line, Column: se.Pos.Col}
	} else {
		value, err := res.JSON()
		if err != nil {
			return nil, err
		}
		run.Result = value
		out.Value, out.Steps = json.RawMessage(value), res.Steps
		if len(value) > scriptValueBytes {
			out.Value = text.ClipBytes(string(value), scriptValueBytes, text.CutBytes)
		}
		total := 0
		for i, p := range res.Prints {
			if total += len(p); total > scriptPrintsBytes {
				out.PrintsLeftOut = len(res.Prints) - i
				break
			}
			out.Prints = append(out.Prints, p)
		}
	}
	n, err := s.folder.RecordScriptRun(in.Name, run)
	if err != nil {
		return nil, err
	}
	if err := j.Append(operator.Entry{Kind: operator.EntryScriptRun, Script: &operator.ScriptEffect{Name: in.Name, Run: n}}); err != nil {
		return nil, err
	}
	out.Run, out.Record = n, fmt.Sprintf("operator/scripts/%s.%d.json", in.Name, n)
	return out, nil
}

type scriptsOut struct {
	Scripts []operator.Script `json:"scripts"`
	Total   int               `json:"total"`
	Next    int               `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

func (s *Server) scriptList(_ context.Context, in pageIn) (any, error) {
	all, err := s.folder.Scripts()
	if err != nil {
		return nil, err
	}
	page, next, more, err := pageItems(all, in.Offset, in.Limit, Name("script.list"), "scripts", func(_ int, sc operator.Script) operator.Script { return sc })
	if err != nil {
		return nil, err
	}
	return scriptsOut{Scripts: page, Total: len(all), Next: next, More: more}, nil
}

// joinLines folds a list into the lines of one text.
func joinLines(lines []string) string {
	var keep []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}
