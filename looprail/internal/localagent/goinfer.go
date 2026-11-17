package localagent

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	"github.com/townsendmerino/goinfer/chat"
	"github.com/townsendmerino/goinfer/constrain"
	"github.com/townsendmerino/goinfer/decoder"
	"github.com/townsendmerino/goinfer/tokenizer"
)

// DefaultMaxTokens is how many tokens a reply may hold when the llm row's
// config sets no max_tokens.
const DefaultMaxTokens = 2048

// gguf is a GGUF model goinfer runs in this process.
type gguf struct {
	m         *decoder.Model
	tok       *tokenizer.Tokenizer
	tmpl      *chat.Template
	stop      []int
	maxTokens int
}

// Load loads the GGUF file at path with goinfer. config holds the llm row's
// options; max_tokens is the only one.
func Load(path string, config map[string]string) (Model, error) {
	maxTokens := DefaultMaxTokens
	for k, v := range config {
		if k != "max_tokens" {
			return nil, fmt.Errorf("goinfer has no option %q; it takes max_tokens", k)
		}
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("max_tokens %q is not a positive whole number", v)
		}
		maxTokens = n
	}
	tok, err := tokenizer.LoadGGUF(path)
	if err != nil {
		return nil, fmt.Errorf("tokenizer of %s: %w", path, err)
	}
	tmpl, err := chat.Detect(chat.Meta{ChatTemplate: tok.ChatTemplate(), HasToken: tok.Has})
	if err != nil {
		return nil, fmt.Errorf("chat template of %s: %w", path, err)
	}
	// DirectLoad keeps goinfer from writing its weight cache beside the
	// model file.
	m, err := decoder.Load(path, decoder.Options{Quant: "int4", DirectLoad: true})
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	g := &gguf{m: m, tok: tok, tmpl: tmpl, maxTokens: maxTokens}
	for _, id := range []int{tok.Special().EOS, tok.Special().EndOfTurn} {
		if id >= 0 {
			g.stop = append(g.stop, id)
		}
	}
	for _, s := range tmpl.Stops().Strings {
		if id, ok := tok.TokenID(s); ok {
			g.stop = append(g.stop, id)
		}
	}
	return g, nil
}

func (g *gguf) Generate(ctx context.Context, turns []Turn, schema []byte) (Reply, error) {
	conv := make([]chat.Turn, len(turns))
	for i, t := range turns {
		conv[i] = chat.Turn{Role: t.Role, Content: t.Content}
	}
	ids, err := g.tok.EncodeSegments(g.tmpl.RenderSegments("", conv), false)
	if err != nil {
		return Reply{}, fmt.Errorf("encode the prompt: %w", err)
	}
	params := decoder.SamplingParams{StopIDs: g.stop}
	if schema != nil {
		grammar, err := grammarOf(schema)
		if err != nil {
			return Reply{}, fmt.Errorf("the outputs' JSON schema: %w", err)
		}
		mask := constrain.NewMasker(grammar, constrain.TokenBytes(g.m.Config().VocabSize, g.tok.TokenText), g.stop).StopWhenComplete()
		params.LogitProcessor = mask.Process
	}
	ch, gen := g.m.Generate(ctx, ids, g.maxTokens, params)
	var out []int
	for id := range ch {
		out = append(out, id)
	}
	r := Reply{In: len(ids), Out: len(out)}
	if err := gen.Err(); err != nil {
		return r, fmt.Errorf("generate: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if r.Text, err = g.tok.Decode(out); err != nil {
		return r, fmt.Errorf("decode the reply: %w", err)
	}
	return r, nil
}

func grammarOf(schema []byte) (constrain.Grammar, error) {
	if bytes.Equal(schema, AnyJSON) {
		return constrain.JSON(), nil
	}
	return constrain.JSONSchema(schema)
}

func (g *gguf) Close() error {
	return g.m.Close()
}
