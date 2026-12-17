package kinds

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// secrets are the values of the variables an api or mcp step references as
// {{ env.<NAME> }}, taken from looprail's environment. Everything the step
// writes, its log records, its live lines, its error and its outputs, and
// so the checkpoint and the events, goes through hide first, which
// replaces each value with [env.<NAME>].
type secrets struct {
	values map[string]string
	// more, unless it is nil, are values that may grow while the step
	// runs, each to its label, as the tokens of a server's grant are
	// (LRP-0046), and held how many of them hide holds.
	more func() map[string]string
	mu   sync.Mutex
	held int
	hide *strings.Replacer
	// longest is the length of the longest text hide replaces.
	longest int
}

func lookupSecrets(names []string) (*secrets, error) {
	values := map[string]string{}
	var missing []string
	for _, n := range names {
		v, ok := os.LookupEnv(n)
		if !ok {
			missing = append(missing, "$"+n)
			continue
		}
		values[n] = v
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s not set in looprail's environment", strings.Join(missing, ", "))
	}
	return newSecrets(values), nil
}

// newSecrets hides values, a variable's name to its value.
func newSecrets(values map[string]string) *secrets {
	s := &secrets{values: values}
	s.hide, s.longest = hiding(values, nil)
	return s
}

// and is s hiding the values more gives too, each value to its label, and
// those it gives later, as the tokens of a server's grant renewed mid-step
// are (LRP-0046). more only grows.
func (s *secrets) and(more func() map[string]string) *secrets {
	out := &secrets{values: s.values, more: more}
	out.hide, out.longest = s.hide, s.longest
	return out
}

// hiding is the replacer that hides values, each as [env.<NAME>], and
// labelled, each value to the label it is hidden as, [<label>], with the
// length of the longest text it replaces. A value of both is hidden as
// the variable.
func hiding(values, labelled map[string]string) (*strings.Replacer, int) {
	type form struct{ text, name string }
	var forms []form
	add := func(v, shown string) {
		if v == "" {
			return
		}
		forms = append(forms, form{v, shown})
		quoted, _ := json.Marshal(v)
		for _, f := range []string{string(quoted[1 : len(quoted)-1]), url.QueryEscape(v), url.PathEscape(v)} {
			if f != v {
				forms = append(forms, form{f, shown})
			}
		}
	}
	env := map[string]bool{}
	for n, v := range values {
		add(v, "env."+n)
		env[v] = true
	}
	for v, label := range labelled {
		if !env[v] {
			add(v, label)
		}
	}
	// Longest first, so a value that holds another is hidden whole.
	slices.SortFunc(forms, func(a, b form) int {
		return cmp.Or(cmp.Compare(len(b.text), len(a.text)), strings.Compare(a.text, b.text))
	})
	longest := 0
	if len(forms) > 0 {
		longest = len(forms[0].text)
	}
	pairs := make([]string, 0, 2*len(forms))
	for _, f := range forms {
		pairs = append(pairs, f.text, "["+f.name+"]")
	}
	return strings.NewReplacer(pairs...), longest
}

func (s *secrets) Hide(text string) string {
	return s.replacer().Replace(text)
}

// replacer is the replacer that hides every value, those more gave since
// it was made included.
func (s *secrets) replacer() *strings.Replacer {
	if s.more == nil {
		return s.hide
	}
	more := s.more()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(more) != s.held {
		s.hide, s.longest = hiding(s.values, more)
		s.held = len(more)
	}
	return s.hide
}

func (s *secrets) hideValue(v any) any {
	switch v := v.(type) {
	case string:
		return s.Hide(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[s.Hide(k)] = s.hideValue(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = s.hideValue(e)
		}
		return out
	}
	return v
}

// result hides the values in what a runner returns. A CommandError keeps
// its type, so the step's question still names its log.
func (s *secrets) result(r engine.Result) engine.Result {
	var ce *engine.CommandError
	switch {
	case errors.As(r.Err, &ce):
		r.Err = &engine.CommandError{Msg: s.Hide(ce.Msg), Output: s.Hide(ce.Output), Log: ce.Log}
	case r.Err != nil:
		r.Err = errors.New(s.Hide(r.Err.Error()))
	}
	if r.Outputs != nil {
		r.Outputs = s.hideValue(r.Outputs).(map[string]any)
	}
	return r
}

// scope resolves env references from the values, and the rest through the
// task's scope.
func (s *secrets) scope(r tmpl.Resolver) envScope {
	return envScope{Resolver: r, values: s.values}
}

type envScope struct {
	tmpl.Resolver
	values map[string]string
}

func (e envScope) Resolve(r tmpl.Ref) (any, bool, error) {
	if r.Parts[0] != spec.EnvNamespace {
		return e.Resolver.Resolve(r)
	}
	v, ok := e.values[r.Parts[1]]
	return v, ok, nil
}

// HidingWriter is a writer that writes whole lines to w with hide applied,
// so a secret split across two writes is still found. Close writes what is
// left after the last line end, and does not close w.
func HidingWriter(w io.Writer, hide func(string) string) io.WriteCloser {
	return &hidingWriter{hide: hide, w: w}
}

// hidingWriter writes whole lines to w with hide applied, so a value split
// across two writes is still found, and hands each line, without its line
// end, to line when it is not nil. Close writes what is left.
type hidingWriter struct {
	hide    func(string) string
	w       io.Writer
	line    func(string)
	mu      sync.Mutex
	partial []byte
}

func (h *hidingWriter) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.partial = append(h.partial, p...)
	i := bytes.LastIndexByte(h.partial, '\n')
	if i < 0 {
		return len(p), nil
	}
	text := h.hide(string(h.partial[:i+1]))
	h.partial = h.partial[i+1:]
	h.lines(text)
	if _, err := io.WriteString(h.w, text); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (h *hidingWriter) lines(text string) {
	if h.line == nil {
		return
	}
	for l := range strings.Lines(text) {
		h.line(strings.TrimRight(l, "\r\n"))
	}
}

func (h *hidingWriter) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.partial) == 0 {
		return nil
	}
	text := h.hide(string(h.partial))
	h.partial = nil
	h.lines(text)
	_, err := io.WriteString(h.w, text)
	return err
}

// responseOutputs checks a response's outputs: the ones the kind sets, plus
// the declared ones picked by name from the JSON object the response holds.
// Other fields of the object are left out.
func responseOutputs(t *engine.Task, own map[string]any, object func() (map[string]any, error)) (map[string]any, error) {
	values := own
	if len(t.Step.Outputs) > 0 {
		m, err := object()
		if err != nil {
			return nil, err
		}
		for name := range t.Step.Outputs {
			if v, ok := m[name]; ok {
				values[name] = spec.Normalize(v)
			}
		}
	}
	return spec.CheckOutputs(t.Step.Out, values)
}

func jsonObject(text string) (map[string]any, error) {
	var m map[string]any
	if err := decodeJSONValue(text, &m); err != nil || m == nil {
		return nil, errors.New("the declared outputs are read from a JSON object, and the response is not one")
	}
	return m, nil
}

// decodeJSONValue reads text as one JSON value into v, numbers as json.Number.
// Text after the value, other than white space, is an error: the body is
// then not JSON.
func decodeJSONValue(text string, v any) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("text follows the JSON value")
	}
	return nil
}

// failed is err as the step's error once its call started: a CommandError
// that names the step's log folder, with err's message as it was.
func failed(t *engine.Task, err error) error {
	dir := t.Log.Dir()
	if err == nil || dir == "" {
		return err
	}
	return &engine.CommandError{Msg: err.Error(), Log: dir}
}

// logOutput writes text, the body or result of a failed call, as output
// records sharing one block.
func logOutput(t *engine.Task, source, text string) {
	if text == "" {
		return
	}
	_ = t.Log.Output(logs.Entry{Source: source}, strings.NewReader(text))
}

// quoteMost is how many characters of an answer an error quotes, on one
// line, the ellipsis included.
const quoteMost = 301
