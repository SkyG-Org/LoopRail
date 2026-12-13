// Package events holds the --std protocol's lines: one type per event
// looprail writes and per reply it reads, the table the Stdio protocol
// section of the site's /guide/ page is built from, and a decoder of one line. The writer (front/std) and every reader
// import it, so they speak one format. It imports nothing under run/: it owns
// the nested types too.
//
// Each event and each reply is one file, named after it, that holds its
// type, its fields' descriptions, its example, and a summary and details of
// when it is sent, and adds itself to the table with register, from that
// file. Adding one needs no edit here. budget_test.go holds every text to
// its length.
//
// A type the run sends as it is, such as Tokens, is declared here once and
// aliased under run/, with no converter. front/std builds the lines from the
// engine's events, and front/design builds the design event from a loaded
// file, for front/std and for the page of looprail render.
package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The two directions of a line: an event looprail writes, a reply it reads.
const (
	DirEvent = "event"
	DirReply = "reply"
)

// Message is one line of the --std protocol, an event looprail writes or a
// reply it reads, as its card in the Stdio protocol section of the site's
// /guide/ page shows it.
type Message struct {
	Name      string `json:"name"`
	Direction string `json:"direction"` // "event" or "reply"
	// Summary is one sentence on when the line is sent, or what it does;
	// Details are the facts that follow it.
	Summary string         `json:"summary"`
	Details []string       `json:"details,omitempty"`
	Example string         `json:"example"`
	Fields  []MessageField `json:"fields"`
}

// MessageField is one field of a line, as the protocol's tables document it.
type MessageField struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

// Field is one static input as the inputs event shows it: what a form needs
// to ask for it. An input with no default is required.
type Field struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Default     any    `json:"default,omitempty"`
	// Schema is the input's JSON Schema: its type and bounds.
	Schema map[string]any `json:"schema,omitempty"`
}

// Doc describes one JSON field of a line: its type and what it holds.
type Doc struct {
	Type string
	What string
}

// Tokens is what agents spent. In and Out count the turns that ended, In
// with every input token, cached ones included; Context is the size of a
// turn still running. Unknown is set when a turn was cut off, by a time
// limit, a token budget or a stop, and its harness did not report what it
// spent: In and Out then leave that turn out.
type Tokens struct {
	In      int  `json:"in"`
	Out     int  `json:"out"`
	Context int  `json:"context,omitempty"`
	Unknown bool `json:"unknown,omitempty"`
}

// Add returns the sum of t and o.
func (t Tokens) Add(o Tokens) Tokens {
	return Tokens{In: t.In + o.In, Out: t.Out + o.Out, Context: t.Context + o.Context, Unknown: t.Unknown || o.Unknown}
}

// String is the tokens as a table shows them: "120.4k in / 6.1k out", with
// ", 45.2k context" while a turn runs, or "-" for none. A cut-off turn's
// unknown spend reads "unknown (cut off)" alone, or " + unknown" after the
// figures.
func (t *Tokens) String() string {
	if t == nil {
		return "-"
	}
	var parts []string
	switch {
	case t.In > 0 || t.Out > 0:
		spent := CountTokens(t.In) + " in / " + CountTokens(t.Out) + " out"
		if t.Unknown {
			spent += " + unknown"
		}
		parts = append(parts, spent)
	case t.Unknown:
		parts = append(parts, "unknown (cut off)")
	}
	if t.Context > 0 {
		parts = append(parts, CountTokens(t.Context)+" context")
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

// CountTokens writes a token count short: 850, 12.3k, 1.24M.
func CountTokens(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1_000_000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.FormatFloat(float64(n)/1_000_000, 'f', 2, 64) + "M"
}

// Changes is what agents changed and read, counted from their tool calls:
// the lines their edits added and removed, and how many distinct files they
// edited and read.
type Changes struct {
	Added       int `json:"added"`
	Removed     int `json:"removed"`
	FilesEdited int `json:"files_edited,omitempty"`
	FilesRead   int `json:"files_read"`
}

// String is the changes as a table shows them: "+12 -3, 4 files read", or
// "-" for none.
func (c *Changes) String() string {
	if c == nil || *c == (Changes{}) {
		return "-"
	}
	edited := ""
	if c.FilesEdited > 0 {
		edited = FilesEdited(c.FilesEdited) + ", "
	}
	return "+" + strconv.Itoa(c.Added) + " -" + strconv.Itoa(c.Removed) + ", " + edited + FilesRead(c.FilesRead)
}

// FilesEdited is a count of files edited: "1 file edited", "4 files edited".
func FilesEdited(n int) string {
	if n == 1 {
		return "1 file edited"
	}
	return strconv.Itoa(n) + " files edited"
}

// FilesRead is a count of files read: "1 file read", "4 files read".
func FilesRead(n int) string {
	if n == 1 {
		return "1 file read"
	}
	return strconv.Itoa(n) + " files read"
}

// ReplyMeta is what any reply may carry beside its own key. Every reply's
// type embeds it, and the protocol documents its fields on every reply.
type ReplyMeta struct {
	// ID names the reply: the run repeats it on the error event the reply
	// causes, and on the outcome that names the reply.
	ID string `json:"id,omitempty"`
	// From is added by the writer of replies.jsonl, and ignored by the
	// run.
	From *From `json:"from,omitempty"`
}

// From is who appended a reply to replies.jsonl: the process and the mode
// it runs in.
type From struct {
	PID  int    `json:"pid"`
	Mode string `json:"mode"`
}

// replyDocs are the fields of ReplyMeta, documented on every reply.
var replyDocs = map[string]Doc{
	"id":        {Type: "string", What: "Optional, on any reply: the sender's name for it, such as r1. The run repeats it as reply on the error event the reply causes and on the outcome that names it, so its writer knows its own."},
	"from":      {Type: "object", What: "Who appended the reply to the run folder's replies.jsonl. The writer of replies.jsonl adds it, a sender never sets it, and the run ignores it."},
	"from.pid":  {Type: "integer", What: "The pid of the process that appended the reply."},
	"from.mode": {Type: "string", What: "The mode that process runs in, such as web or tui."},
}

// entry is one line in the protocol's table.
type entry struct {
	// order is the line's place among those of its direction.
	order     int
	name      string
	direction string
	// summary is one sentence on when the line is sent, or what it does,
	// and details the facts that follow it.
	summary string
	details []string
	// example is a value of the line's type, shown as its example; its
	// type is the line's type, whose JSON fields fields describes by path,
	// such as fields.name.
	example any
	fields  map[string]Doc
	// full, when set, is a value of the line's type with every field it
	// sends set, and the line's fields are the JSON keys it marshals to, in
	// place of every field of the type. The step event uses it, so a field
	// its JSON leaves out when zero is not listed.
	full any
	// key names a reply: the one key whose presence makes a line this
	// reply. Events are named by their event field.
	key string
}

// docs are the docs of the line's fields by path: its fields, and on a
// reply also replyDocs, the fields of ReplyMeta.
func (e entry) docs() map[string]Doc {
	if e.direction != DirReply {
		return e.fields
	}
	docs := make(map[string]Doc, len(e.fields)+len(replyDocs))
	maps.Copy(docs, e.fields)
	maps.Copy(docs, replyDocs)
	return docs
}

var table []entry

// register adds a line to the protocol's table. Each event's and reply's
// file calls it from its init.
func register(e entry) {
	if i := slices.IndexFunc(table, func(o entry) bool { return o.direction == e.direction && o.name == e.name }); i >= 0 {
		panic("events: " + e.direction + " " + e.name + " is registered twice")
	}
	table = append(table, e)
}

// sorted is the table, the events and then the replies, each in their order.
func sorted() []entry {
	out := slices.Clone(table)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].direction != out[j].direction {
			return out[i].direction == DirEvent
		}
		return out[i].order < out[j].order
	})
	return out
}

// Protocol is the --std protocol as the code speaks it: every event and
// then every reply, each with its fields. It fails when a field of a line's
// type has no description.
func Protocol() ([]Message, error) {
	var msgs []Message
	for _, e := range sorted() {
		m, err := e.message()
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	return msgs, nil
}

func (e entry) message() (Message, error) {
	b, err := json.Marshal(e.example)
	if err != nil {
		return Message{}, err
	}
	keys := map[string]bool{}
	if e.full != nil {
		full, err := json.Marshal(e.full)
		if err != nil {
			return Message{}, err
		}
		var m map[string]any
		if err := json.Unmarshal(full, &m); err != nil {
			return Message{}, err
		}
		jsonKeys("", m, keys)
	} else {
		walk("", reflect.TypeOf(e.example), keys)
	}
	docs := e.docs()
	if e.direction == DirReply {
		for k := range replyDocs {
			keys[k] = true
		}
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	fields := make([]MessageField, len(names))
	var missing []string
	for i, k := range names {
		doc := docs[k]
		if doc.What == "" {
			missing = append(missing, k)
		}
		fields[i] = MessageField{Name: k, Type: doc.Type, Description: doc.What}
	}
	if len(missing) > 0 {
		return Message{}, fmt.Errorf("--std %s %s has no description for %s", e.direction, e.name, strings.Join(missing, ", "))
	}
	return Message{Name: e.name, Direction: e.direction, Summary: e.summary, Details: slices.Clone(e.details), Example: pretty(b), Fields: fields}, nil
}

func pretty(b []byte) string {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return string(b)
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(b)
	}
	return string(out)
}

var timeType = reflect.TypeFor[time.Time]()

// exampleSaved and exampleLater are the times the examples show.
var (
	exampleSaved = time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	exampleLater = exampleSaved.Add(3*time.Minute + 7*time.Second)
)

// walk adds the JSON path of every field of t, and of the structs it holds,
// to keys. A dotted path is a field of a nested object (fields.name).
func walk(prefix string, t reflect.Type, keys map[string]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for sf := range t.Fields() {
		name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		keys[path] = true
		ft := sf.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Slice || ft.Kind() == reflect.Map {
			ft = ft.Elem()
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
		}
		if ft.Kind() == reflect.Struct && ft != timeType {
			walk(path, ft, keys)
		}
	}
}

// jsonKeys adds the path of every key of m, and of the objects it holds, to
// keys.
func jsonKeys(prefix string, m map[string]any, keys map[string]bool) {
	for k, v := range m {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		keys[path] = true
		if o, ok := v.(map[string]any); ok {
			jsonKeys(path, o, keys)
		}
	}
}

// Line is one decoded line: its direction, its name, and its value, a
// pointer to the line's type, such as *Step or *AnswerReply.
type Line struct {
	Direction string
	Name      string
	Value     any
}

// ErrUnknown is the error of a line that is no event or reply of the table.
var ErrUnknown = errors.New("not an event or reply of the --std protocol")

// Decode reads one line of the protocol: an event, named by its event
// field, or a reply, named by the first key of the table's replies it holds.
func Decode(line []byte) (Line, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(line, &keys); err != nil || keys == nil {
		return Line{}, errors.New("not a JSON object")
	}
	var name string
	if raw, ok := keys["event"]; ok {
		if err := json.Unmarshal(raw, &name); err != nil {
			return Line{}, fmt.Errorf("event is not a string: %w", err)
		}
	}
	for _, e := range sorted() {
		if e.direction == DirEvent && e.name == name || e.direction == DirReply && name == "" && keys[e.key] != nil {
			v := reflect.New(reflect.TypeOf(e.example))
			dec := json.NewDecoder(bytes.NewReader(line))
			dec.UseNumber()
			if err := dec.Decode(v.Interface()); err != nil {
				return Line{}, fmt.Errorf("%s %s: %w", e.direction, e.name, err)
			}
			return Line{Direction: e.direction, Name: e.name, Value: v.Interface()}, nil
		}
	}
	return Line{}, ErrUnknown
}

// ReplyKeys are the keys that name a reply, in the table's order.
func ReplyKeys() []string {
	var keys []string
	for _, e := range sorted() {
		if e.direction == DirReply {
			keys = append(keys, e.key)
		}
	}
	return keys
}
