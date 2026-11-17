package engine

import (
	"context"
	"io"
	"sync/atomic"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

type closer struct{ closed *atomic.Int32 }

func (c closer) Close() error {
	c.closed.Add(1)
	return nil
}

func named(lifetime, model string) *looprail.NamedAgent {
	return &looprail.NamedAgent{Lifetime: lifetime, LLM: []*looprail.LLM{{Provider: "claude", Model: model}}}
}

func TestPoolRefusesAChildThatRedefinesAnAgent(t *testing.T) {
	p := NewPool()
	if err := p.Define(map[string]*looprail.NamedAgent{"coder": named(looprail.LifetimeItem, "opus")}); err != nil {
		t.Fatal(err)
	}
	if err := p.Define(map[string]*looprail.NamedAgent{"coder": named(looprail.LifetimeItem, "opus"), "helper": named(looprail.LifetimeRun, "")}); err != nil {
		t.Errorf("the same agent and a new one: %v", err)
	}
	if err := p.Define(map[string]*looprail.NamedAgent{"coder": named(looprail.LifetimeRun, "opus")}); err == nil {
		t.Error("another lifetime was accepted")
	}
	if err := p.Define(map[string]*looprail.NamedAgent{"coder": named(looprail.LifetimeItem, "sonnet")}); err == nil {
		t.Error("another llm was accepted")
	}
}

func TestPoolKeys(t *testing.T) {
	p := NewPool()
	p.Define(map[string]*looprail.NamedAgent{
		"coder": named(looprail.LifetimeItem, ""), "triager": named(looprail.LifetimeRun, ""), "once": named(looprail.LifetimeStep, ""),
	})
	a, _ := p.Key("coder", "w[2]/each[0]")
	b, _ := p.Key("coder", "w[3]/each[0]")
	if a == b {
		t.Errorf("items w[2] and w[3] share the key %q", a)
	}
	r1, _ := p.Key("triager", "w[2]")
	r2, _ := p.Key("triager", "w[3]")
	if r1 != r2 {
		t.Errorf("a run agent's keys differ by item: %q, %q", r1, r2)
	}
	for _, name := range []string{"once", "unknown"} {
		if _, ok := p.Key(name, ""); ok {
			t.Errorf("%s is pooled", name)
		}
	}
	if _, ok := (*Pool)(nil).Key("coder", ""); ok {
		t.Error("a nil pool pools")
	}
}

func TestPoolSharesHoldsAndClosesSessions(t *testing.T) {
	p := NewPool()
	p.Define(map[string]*looprail.NamedAgent{"coder": named(looprail.LifetimeItem, "")})
	var started, closed atomic.Int32
	start := func() (io.Closer, error) {
		started.Add(1)
		return closer{&closed}, nil
	}
	ctx := context.Background()
	outer, _ := p.Key("coder", "w[0]")
	inner, _ := p.Key("coder", "w[0]/x[1]")
	other, _ := p.Key("coder", "w[1]")
	_, release, err := p.Acquire(ctx, outer, start)
	if err != nil {
		t.Fatal(err)
	}
	busy, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := p.Acquire(busy, outer, start); err == nil {
		t.Error("a held session was handed out twice")
	}
	release()
	for _, key := range []string{outer, inner, other} {
		_, release, err := p.Acquire(ctx, key, start)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if started.Load() != 3 {
		t.Errorf("started %d sessions, want 3", started.Load())
	}
	if err := p.CloseItem("w[0]"); err != nil {
		t.Fatal(err)
	}
	if closed.Load() != 2 {
		t.Errorf("closing item w[0] closed %d sessions, want its own and its nested item's", closed.Load())
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if closed.Load() != 3 {
		t.Errorf("closed %d sessions in all, want 3", closed.Load())
	}
}
