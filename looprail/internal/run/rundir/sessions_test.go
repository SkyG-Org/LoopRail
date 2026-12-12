package rundir

import (
	"reflect"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

func TestSessionsKeepsTheRecordsARunContinuesWith(t *testing.T) {
	dir := t.TempDir()
	if recs, err := ReadSessions(dir); err != nil || recs != nil {
		t.Fatalf("a folder with no sessions: %v, %v", recs, err)
	}
	want := map[string]engine.SessionRecord{"run/coder": {Agent: "coder", ID: "s-1", Row: 1, Provider: "claude", Model: "haiku", Cwd: "/w"}}
	if err := (Sessions{Dir: dir}).Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSessions(dir); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("read %v, %v; want %v", got, err, want)
	}
}
