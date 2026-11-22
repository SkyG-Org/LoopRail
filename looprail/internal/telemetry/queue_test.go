package telemetry_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
)

func writeQueue(t *testing.T, lines []string) string {
	t.Helper()
	dir := telemetryDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "queue.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func queueLines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(telemetryDir(t), "queue.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func commandLine(ms int, at time.Time) string {
	return fmt.Sprintf(`{"v":1,"id":"6f1c0000-0000-4000-8000-000000000000","at":%q,"version":%q,"os":"linux","arch":"amd64","event":"command","command":"run","exit":0,"ms":%d}`,
		at.UTC().Format(time.RFC3339), telemetrytest.Version, ms)
}

func TestTheQueueKeepsItsLastLines(t *testing.T) {
	telemetrytest.On(t)
	var lines []string
	for i := range telemetry.MaxQueueLines {
		lines = append(lines, fmt.Sprintf(`{"n":%d}`, i))
	}
	writeQueue(t, lines)
	telemetry.Record(telemetry.CommandEvent{Command: "run"})

	got := queueLines(t)
	if len(got) != telemetry.MaxQueueLines {
		t.Fatalf("the queue holds %d lines, want %d", len(got), telemetry.MaxQueueLines)
	}
	if got[0] != `{"n":1}` || !strings.Contains(got[len(got)-1], `"event":"command"`) {
		t.Fatalf("the queue runs from %s to %s, want the oldest line dropped", got[0], got[len(got)-1])
	}
}

func TestTheQueueKeepsUnderItsSize(t *testing.T) {
	telemetrytest.On(t)
	pad := strings.Repeat("x", 1000)
	var lines []string
	for i := range telemetry.MaxQueueBytes / 1000 {
		lines = append(lines, fmt.Sprintf(`{"n":%d,"pad":%q}`, i, pad))
	}
	writeQueue(t, lines)
	telemetry.Record(telemetry.CommandEvent{Command: "run"})

	fi, err := os.Stat(filepath.Join(telemetryDir(t), "queue.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > telemetry.MaxQueueBytes {
		t.Fatalf("the queue is %d bytes, over %d", fi.Size(), telemetry.MaxQueueBytes)
	}
	got := queueLines(t)
	if strings.HasPrefix(got[0], `{"n":0,`) || !strings.Contains(got[len(got)-1], `"event":"command"`) {
		t.Fatalf("the oldest line was kept, or the new one lost")
	}
}

func TestAMalformedLineIsSkipped(t *testing.T) {
	telemetrytest.On(t)
	writeQueue(t, []string{"not json", commandLine(7, time.Now()), `{"event":"nonsense","at":"2026-01-01T00:00:00Z"}`, `{"half":`})
	telemetry.Record(telemetry.CommandEvent{Command: "validate"})

	if n := len(queueLines(t)); n != 5 {
		t.Fatalf("the queue holds %d lines, want 5", n)
	}
	var items []telemetrytest.Item
	if err := json.Unmarshal(telemetry.Batch(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Payload.Data["ms"] != 7.0 || items[1].Payload.Data["command"] != "validate" {
		t.Fatalf("batch = %+v, want the two good events", items)
	}
}
