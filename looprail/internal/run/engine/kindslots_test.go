package engine

import (
	"context"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestKindSlotsAreSharedAndWait(t *testing.T) {
	dir := t.TempDir()
	// Two processes with different limits share the lower slots.
	a := &KindSlots{Dir: dir, Limits: map[string]int{"shell": 2}, Poll: 5 * time.Millisecond}
	b := &KindSlots{Dir: dir, Limits: map[string]int{"shell": 1}, Poll: 5 * time.Millisecond}
	ctx := context.Background()
	first, err := a.Acquire(ctx, "shell", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Acquire(ctx, "shell", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := a.Running("shell", 2); n != 2 {
		t.Errorf("running %d, not 2", n)
	}
	waited := make(chan int, 1)
	got := make(chan error, 1)
	go func() {
		release, err := b.Acquire(ctx, "shell", func(max int) { waited <- max })
		if err == nil {
			release()
		}
		got <- err
	}()
	if max := <-waited; max != 1 {
		t.Errorf("waited at max %d", max)
	}
	second()
	select {
	case err := <-got:
		t.Fatalf("took slot 1, above its limit: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	first()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "every slot to be free", func() bool { return a.Running("shell", 2) == 0 })
}

func TestKindSlotsCancelAndUncapped(t *testing.T) {
	k := &KindSlots{Dir: t.TempDir(), Limits: map[string]int{"agent": 1}, Poll: 5 * time.Millisecond}
	held, err := k.Acquire(context.Background(), "agent", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer held()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := k.Acquire(ctx, "agent", nil); err == nil {
		t.Error("a cancelled wait took a slot")
	}
	for _, kind := range []string{"", "mcp"} {
		release, err := k.Acquire(context.Background(), kind, func(int) { t.Errorf("%q waited", kind) })
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	var none *KindSlots
	release, err := none.Acquire(context.Background(), "agent", nil)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestStepKindLimits(t *testing.T) {
	for kind, want := range map[string]string{
		spec.KindAgent: "agent", spec.KindAgentGate: "agent", spec.KindShell: "shell", spec.KindShellGate: "shell",
		spec.KindMCP: "mcp", spec.KindAPI: "api", spec.KindDecisionModel: "api", spec.KindHuman: "", spec.KindLooprail: "",
		spec.KindScript: "script",
	} {
		if got := (&spec.Step{Kind: kind}).KindLimit(); got != want {
			t.Errorf("%s counts against %q, not %q", kind, got, want)
		}
	}
	if d := spec.DefaultKindLimits(4); d["agent"] != 30 || d["shell"] != 40 || d["mcp"] != 50 || d["api"] != 50 || d["script"] != 16 {
		t.Errorf("defaults %v", d)
	}
}
