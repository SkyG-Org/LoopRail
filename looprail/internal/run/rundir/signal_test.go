package rundir

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// A signal to a run no process runs is kept only for a step that was
// waiting on until.signal when the run stopped, the last one kept winning,
// and refused with its reason for anything else, an ended run included.
func TestASignalToAStoppedRunIsKeptOnlyForAStepThatWasWaiting(t *testing.T) {
	dir := t.TempDir()
	write := func(st State) {
		t.Helper()
		data, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, StateFile), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	st := State{Looprail: "t", Started: now, Finished: &now, End: EndCancelled, Steps: []engine.StepState{
		{Name: "build", Kind: spec.KindShell, Status: engine.Passed},
		{Name: "q", Kind: spec.KindWait, Status: engine.Running},
		{Name: "later", Kind: spec.KindWait, Status: engine.Pending},
		{Name: "items", Kind: spec.KindWait, Status: engine.Running, Items: []engine.ItemState{{Index: 0, Status: engine.Running}}},
	}}
	write(st)
	if err := SignalWaiting(dir, "q"); err != nil {
		t.Fatal(err)
	}
	SignalWaiting(dir, "items[0]")
	events := `{"event":"run","state":"done","resume":"looprail runs resume t"}` + "\n" + `{"event":"done","exit":130,"end":"cancelled"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, EventsFile), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(target string, fail bool, message string, want engine.SignalOutcome, reason string) {
		t.Helper()
		if a := SignalStoppedRun(dir, target, fail, message); a.Outcome != want || !strings.Contains(a.Reason, reason) {
			t.Errorf("signal to %s: %+v, want %s with %q", target, a, want, reason)
		}
	}
	check("q", true, "the device test failed", engine.SignalKept, "")
	check("q", false, "batch 12 tested", engine.SignalReplaced, "")
	check("items[0]", false, "", engine.SignalKept, "")
	// The events show each signal kept on the last run event, appended
	// again, so a front that reads --std sees it.
	last, err := lastRunEvent(dir)
	if err != nil || string(last["resume"]) != `"looprail runs resume t"` ||
		string(last["signals"]) != `[{"step":"items","item":0,"kept":{}},{"step":"q","kept":{"message":"batch 12 tested"}}]` {
		t.Errorf("last run event %s, %v; want it with the signals kept", last["signals"], err)
	}
	// A signal kept that the events cannot show is still kept, and its
	// sender is told so: never a plain kept that no reader of --std sees.
	broken := filepath.Join(dir, eventsName(2))
	if err := os.Mkdir(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	check("items[0]", true, "", engine.SignalReplaced, "the run's events do not show it")
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	check("later", false, "", engine.SignalRefused, "step later was not waiting on until.signal when the run stopped")
	check("items", false, "", engine.SignalRefused, "step items has for_each")
	check("build", false, "", engine.SignalRefused, "step build is a shell step")
	check("nope", false, "", engine.SignalRefused, "the run has no step nope")
	check("q", false, "two\nlines", engine.SignalRefused, "one line")

	got, err := TakeSignal(dir, "q")
	if err != nil || got == nil || got.Fail || got.Message != "batch 12 tested" {
		t.Fatalf("kept %+v, %v; want the last signal", got, err)
	}
	if again, _ := TakeSignal(dir, "q"); again != nil {
		t.Errorf("a signal taken is kept still: %+v", again)
	}

	st.End = EndPassed
	write(st)
	check("q", false, "", engine.SignalRefused, "the run has ended")
	if again, _ := TakeSignal(dir, "q"); again != nil {
		t.Errorf("a signal to an ended run was kept: %+v", again)
	}
}
