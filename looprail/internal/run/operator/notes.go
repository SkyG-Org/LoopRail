package operator

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Note is what the operator wrote about a step: one short paragraph and the
// issues it saw. Step is empty for a note on the run as a whole.
type Note struct {
	Step   string   `json:"step,omitempty"`
	Text   string   `json:"text"`
	Issues []string `json:"issues,omitempty"`
}

const (
	runHeading  = "run"
	stepHeading = "step "
	issuesLine  = "Issues seen:"
	noIssues    = "Issues seen: none."
)

// oneLine folds s onto one line, so a note's parts cannot break its layout.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func (n Note) markdown() string {
	var b strings.Builder
	if n.Step == "" {
		fmt.Fprintf(&b, "## %s\n\n", runHeading)
	} else {
		fmt.Fprintf(&b, "## %s%s\n\n", stepHeading, oneLine(n.Step))
	}
	fmt.Fprintf(&b, "%s\n\n", oneLine(n.Text))
	var issues []string
	for _, i := range n.Issues {
		if i = oneLine(i); i != "" {
			issues = append(issues, i)
		}
	}
	if len(issues) == 0 {
		b.WriteString(noIssues + "\n\n")
		return b.String()
	}
	b.WriteString(issuesLine + "\n\n")
	for _, i := range issues {
		fmt.Fprintf(&b, "- %s\n", i)
	}
	b.WriteString("\n")
	return b.String()
}

// Hidden is n with hide applied to its text.
func (n Note) Hidden(hide func(string) string) Note {
	n.Text, n.Issues = hide(n.Text), hideAll(hide, n.Issues)
	return n
}

// AppendNote adds a note, its secrets hidden, to the end of notes.md.
func (f *Folder) AppendNote(n Note) error {
	if oneLine(n.Text) == "" {
		return errors.New("a note needs text")
	}
	n = n.Hidden(f.hidden)
	if err := os.MkdirAll(f.root, 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(f.NotesPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	// One write, so two processes appending at once do not interleave.
	if _, err := file.WriteString(n.markdown()); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Notes reads every note in notes.md, oldest first. With no notes.md there
// are none.
func (f *Folder) Notes() ([]Note, error) {
	b, err := os.ReadFile(f.NotesPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseNotes(string(b))
}

func parseNotes(s string) ([]Note, error) {
	var notes []Note
	var lines []string
	for l := range strings.SplitSeq(s, "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	for i := 0; i < len(lines); {
		head, ok := strings.CutPrefix(lines[i], "## ")
		if !ok || i+2 >= len(lines) {
			return nil, fmt.Errorf("notes.md: line %q does not start a note", lines[i])
		}
		var n Note
		if head != runHeading {
			step, ok := strings.CutPrefix(head, stepHeading)
			if !ok {
				return nil, fmt.Errorf("notes.md: heading %q names no step", head)
			}
			n.Step = step
		}
		n.Text = lines[i+1]
		i += 2
		switch lines[i] {
		case noIssues:
			i++
		case issuesLine:
			i++
			for i < len(lines) {
				issue, ok := strings.CutPrefix(lines[i], "- ")
				if !ok {
					break
				}
				n.Issues = append(n.Issues, issue)
				i++
			}
		default:
			return nil, fmt.Errorf("notes.md: note on %q has no issues line", head)
		}
		notes = append(notes, n)
	}
	return notes, nil
}
