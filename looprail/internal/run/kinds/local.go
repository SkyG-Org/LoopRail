package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/localagent"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// local is a conversation looprail runs in its own process, on a model it
// loaded.
type local struct {
	s *localagent.Session
	b *binding
}

func (l *local) Prompt(ctx context.Context, text string) (harness.Turn, error) {
	return l.PromptOutputs(ctx, text, nil)
}

func (l *local) PromptOutputs(ctx context.Context, text string, schema []byte) (harness.Turn, error) {
	r, err := l.s.Prompt(ctx, text, schema)
	if err == nil {
		l.b.message(r.Text)
	}
	return harness.Turn{Text: r.Text, Usage: harness.Usage{InputTokens: r.In, OutputTokens: r.Out, TotalTokens: r.In + r.Out}}, err
}

func (l *local) BackgroundTasks() bool { return false }

func (l *local) SetIdleLimit(time.Duration) {}

func (l *local) Exited() bool { return l.s.Exited() }

func (l *local) Close() error { return l.s.Close() }

// startLocal loads the goinfer model of row, whose model is the path to a
// GGUF file, absolute or from the step's cwd.
func (a Agent) startLocal(u unit, row spec.LLM) (*live, error) {
	path, err := AllowedModel(row.Model)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, errors.New("goinfer: model is required; set it to the path of a .gguf file")
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("goinfer: %w", err)
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		if path, err = filepath.Abs(filepath.Join(u.t.Cwd, path)); err != nil {
			return nil, fmt.Errorf("goinfer: %w", err)
		}
	}
	config := map[string]string{}
	for k, v := range row.Config {
		config[k] = fmt.Sprint(v)
	}
	load := a.load
	if load == nil {
		load = localagent.Load
	}
	b := &binding{}
	b.bind(&u)
	fmt.Fprintf(b, "looprail: goinfer loads %s\n", path)
	m, err := load(path, config)
	if err != nil {
		return nil, fmt.Errorf("goinfer: %w", err)
	}
	return &live{conversation: &local{s: localagent.New(m), b: b}, b: b}, nil
}

// OutputSchema is the JSON schema of the object a step's agent ends with,
// or localagent.AnyJSON when a list output declares no items.
func OutputSchema(s *spec.Step) ([]byte, error) {
	if freeList(s.Out) {
		return localagent.AnyJSON, nil
	}
	return json.Marshal(objectSchema(s.Out))
}

func freeList(decls map[string]*spec.Decl) bool {
	for _, d := range decls {
		if d.Type == "list" && (d.Items == nil || freeList(d.Items)) {
			return true
		}
	}
	return false
}

func objectSchema(decls map[string]*spec.Decl) map[string]any {
	props := map[string]any{}
	for name, d := range decls {
		props[name] = declSchema(d)
	}
	required := slices.Sorted(maps.Keys(decls))
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
}

func declSchema(d *spec.Decl) map[string]any {
	switch d.Type {
	case "enum":
		return map[string]any{"enum": d.Values}
	case "bool":
		return map[string]any{"type": "boolean"}
	case "int":
		return map[string]any{"type": "integer"}
	case "float":
		return map[string]any{"type": "number"}
	case "list":
		return map[string]any{"type": "array", "items": objectSchema(d.Items)}
	}
	return map[string]any{"type": "string"}
}
