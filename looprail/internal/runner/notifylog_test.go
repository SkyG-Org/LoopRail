package runner

import (
	"fmt"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// A notify command that fails on the run's end runs once the run's log
// closed: its line still reaches the run's log, in the run's session.
func TestNotifyLogKeepsWhatComesAfterTheLogClosed(t *testing.T) {
	dir := t.TempDir()
	var l notifyLog
	l.line("before the log opened")
	log, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.open(dir, log)
	l.line("while the run goes")
	l.close()
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	l.line("notifications: the notify command failed")
	l.finish()

	page, err := logs.Search(dir, logs.Query{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range page.Records {
		got = append([]string{fmt.Sprintf("%d:%s", r.Session, r.Text)}, got...)
	}
	want := "[1:before the log opened 1:while the run goes 1:notifications: the notify command failed]"
	if fmt.Sprint(got) != want {
		t.Errorf("logged %v, want %s", got, want)
	}
}
