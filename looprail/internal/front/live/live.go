// Package live is what every front end makes of a run's log records: the
// kind of live line a record stands for, its text as lines or as one line,
// and the bounds of what a view keeps of them. Each front end draws the
// lines in its own way, and Sign gives a record as the Gen view's agent card
// reads it. It imports run/logs and nothing else under run/.
package live

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// The kinds of a live line.
const (
	Thought = "thought"
	Message = "message"
	Log     = "log"
	Command = "command"
	Tool    = "tool"
	File    = "file"
	// Decision is a line for what the run decided about a step: a gate's
	// verdict, a skip, a failure or a loop going round again. No record
	// stands for one.
	Decision = "decision"
)

// Bounds of what a view keeps of a record's text.
const (
	// TextBound is how many bytes of a line's text Tail keeps.
	TextBound = 4000
	// SummaryWidth is how many characters of a record's text Summary
	// keeps.
	SummaryWidth = 160
)

// Of is the live line a log record stands for: a unit's thinking,
// messages, commands, tool calls, output and files. Any other record
// stands for none.
func Of(r logs.Record) (kind, text string, ok bool) {
	switch r.Kind {
	case logs.KindThought:
		return Thought, r.Text, true
	case logs.KindMessage:
		return Message, r.Text, true
	case logs.KindCall:
		if r.Source == logs.SourceAgent {
			return Tool, "call: " + r.Text, true
		}
		return Command, r.Text, true
	case logs.KindResult:
		if r.Source == logs.SourceAgent {
			return Tool, logs.ResultText(r), true
		}
	case logs.KindOutput, logs.KindStderr:
		return Log, r.Text, true
	case logs.KindFile:
		return File, r.Text, true
	}
	return "", "", false
}

// Lines are the lines of a record's text, as logs.ResultText gives it.
func Lines(r logs.Record) []string {
	return strings.Split(strings.TrimRight(logs.ResultText(r), "\n"), "\n")
}

// OneLine is a record on one line: the first line of its text, then the
// first line of a failed tool call's error after ": ". A view with one line
// per record shows it so.
func OneLine(r logs.Record) string {
	text, _, _ := strings.Cut(strings.TrimSpace(r.Text), "\n")
	if e := logs.ResultError(r); e != "" {
		first, _, _ := strings.Cut(e, "\n")
		text += ": " + strings.TrimSpace(first)
	}
	return text
}

// Summary is OneLine cut to SummaryWidth characters.
func Summary(r logs.Record) string {
	text := OneLine(r)
	if runes := []rune(text); len(runes) > SummaryWidth {
		return string(runes[:SummaryWidth]) + "…"
	}
	return text
}

// Tail is the last TextBound bytes of a line's text.
func Tail(s string) string {
	if len(s) <= TextBound {
		return s
	}
	return s[len(s)-TextBound:]
}

// Last are the last most of lines, in an array of their own once it drops
// some. A most of 0 or below keeps them all.
func Last[T any](lines []T, most int) []T {
	if over := len(lines) - most; most > 0 && over > 0 {
		return slices.Clone(lines[over:])
	}
	return lines
}

// Sign is the record r of an agent step's log as the Gen view's agent card
// reads it, false for a record it does not read: a thought, a message, a
// tool call and its result, and a file it edited or read.
func Sign(r logs.Record) (gen.Sign, bool) {
	if r.Source != logs.SourceAgent {
		return gen.Sign{}, false
	}
	s := gen.Sign{Seq: r.Seq, At: r.At, Block: r.Block, Text: r.Text}
	switch r.Kind {
	case logs.KindThought:
		s.Kind = gen.SignThought
	case logs.KindMessage:
		s.Kind = gen.SignMessage
	case logs.KindCall:
		s.Kind = gen.SignCall
		var d logs.AgentCallData
		if json.Unmarshal(r.Data, &d) == nil {
			s.Tool = d.Name
		}
		if s.Tool == "" {
			s.Tool, _, _ = strings.Cut(r.Text, " ")
		}
	case logs.KindResult:
		s.Kind = gen.SignResult
	case logs.KindFile:
		s.Kind = gen.SignFile
		var d logs.FileData
		if json.Unmarshal(r.Data, &d) == nil {
			s.Edited = d.Edited
		}
		s.Path = strings.TrimSpace(r.Text)
	default:
		return gen.Sign{}, false
	}
	return s, true
}
