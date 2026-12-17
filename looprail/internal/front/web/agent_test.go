package web

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// The Gen view's agent card reads an agent's thoughts, messages, tool
// calls with their results, and files from the run's log records, by the
// kinds and data run/logs writes; it reads no other source's record.
func TestTheAgentCardReadsTheLogsRecords(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	data := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	for _, c := range []struct {
		r    logs.Record
		kind string
		ok   bool
	}{
		{logs.Record{Source: logs.SourceAgent, Kind: logs.KindThought, Text: "Reading."}, gen.SignThought, true},
		{logs.Record{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "Done."}, gen.SignMessage, true},
		{logs.Record{Source: logs.SourceAgent, Kind: logs.KindCall, Text: "Bash ls", Data: data(logs.AgentCallData{ID: "1", Name: "Bash"})}, gen.SignCall, true},
		{logs.Record{Source: logs.SourceAgent, Kind: logs.KindResult, Text: "done"}, gen.SignResult, true},
		{logs.Record{Source: logs.SourceAgent, Kind: logs.KindFile, Text: "a.go", Data: data(logs.FileData{Edited: true})}, gen.SignFile, true},
		{logs.Record{Source: logs.SourceShell, Kind: logs.KindCall, Text: "make"}, "", false},
		{logs.Record{Source: logs.SourceAgent, Kind: logs.KindStderr, Text: "x"}, "", false},
	} {
		s, ok := gen.SignOf(7, at, c.r.Source, c.r.Kind, "7", c.r.Text, c.r.Data)
		if ok != c.ok || ok && (s.Kind != c.kind || s.Seq != 7 || !s.At.Equal(at)) {
			t.Errorf("%s %s: %+v, %v", c.r.Source, c.r.Kind, s, ok)
		}
		if c.kind == gen.SignCall && s.Tool != "Bash" || c.kind == gen.SignFile && (!s.Edited || s.Path != "a.go") {
			t.Errorf("%s: %+v", c.kind, s)
		}
	}
}
