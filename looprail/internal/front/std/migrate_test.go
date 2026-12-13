package std

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestMigrateUpdatesCancelsAndRefusesWhenNotOpen(t *testing.T) {
	s, in, out := pipe(t)
	io.WriteString(in, `{"id":"r0","migrate":{"update":true}}`+"\n")
	if got := out.next(); got["error"] != "not waiting" || got["reply"] != "r0" {
		t.Errorf("a migrate reply with no offer open: %v", got)
	}

	ev := events.Migrate{Event: "migrate", File: "wf.toml", From: "0.9.0", To: "1.0.0", Files: []events.MigrateFile{{Path: "wf.toml", Version: "0.9.0", Automatic: 14}}}
	tries := 0
	try := func(events.MigrateChoice) []events.Error {
		tries++
		if tries == 1 {
			return []events.Error{{Error: events.Refused, Message: "wf.toml cannot be written"}}
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.Migrate(context.Background(), ev, try) }()
	if got := out.next(); got["event"] != "migrate" || got["file"] != "wf.toml" || got["to_version"] != "1.0.0" {
		t.Fatalf("event %v", got)
	}
	io.WriteString(in, `{"migrate":1}`+"\n")
	if got := out.next(); got["error"] != "bad input" || got["field"] != "migrate" {
		t.Errorf("an answer that is no object: %v", got)
	}
	io.WriteString(in, `{"id":"r1","migrate":{"update":true}}`+"\n")
	if got := out.next(); got["error"] != "refused" || got["reply"] != "r1" {
		t.Errorf("the error of the update: %v", got)
	}
	io.WriteString(in, `{"migrate":{"update":true}}`+"\n")
	if err := <-done; err != nil || tries != 2 {
		t.Fatalf("an update: %v after %d tries", err, tries)
	}

	go func() { done <- s.Migrate(context.Background(), ev, nil) }()
	out.next()
	io.WriteString(in, `{"migrate":{"update":false}}`+"\n")
	if err := <-done; !errors.Is(err, events.ErrDeclined) {
		t.Errorf("a cancelled offer: %v", err)
	}
}

// Migrate ends once stdin closes, and Migrated and OlderSpec send their
// lines.
func TestMigrateEndsOnStdinClosedAndSendsWhatChanged(t *testing.T) {
	closed := New(strings.NewReader(""), io.Discard)
	if err := closed.Migrate(context.Background(), events.Migrate{Event: "migrate"}, nil); err == nil {
		t.Error("Migrate returned nothing once stdin closed")
	}

	s, _, out := pipe(t)
	go s.Migrated(events.Migrated{File: "wf.toml", To: "1.0.0", Files: []events.MigratedFile{{Path: "child.toml", Backup: "child.toml.0.9.0.bak"}}})
	got := out.next()
	files, _ := got["files"].([]any)
	if got["event"] != "migrated" || len(files) != 1 || files[0].(map[string]any)["backup"] != "child.toml.0.9.0.bak" {
		t.Errorf("migrated %v", got)
	}
	go s.OlderSpec("wf.toml declares spec 0.9.0", events.Migrate{Event: "migrate", File: "wf.toml"})
	got = out.next()
	if m, _ := got["migrate"].(map[string]any); got["event"] != "error" || got["error"] != "older spec" || m["file"] != "wf.toml" {
		t.Errorf("older spec %v", got)
	}
}
