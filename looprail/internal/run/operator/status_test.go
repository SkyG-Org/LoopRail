package operator

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// An update appended to the folder reads back the same, oldest first, with
// a secret in its text hidden and its lines folded.
func TestStatusesRoundTrip(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	if got, err := f.Statuses(); err != nil || got != nil {
		t.Fatalf("no status.jsonl: %v, %v", got, err)
	}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	first := Status{Time: at, Headline: "Tests\npass; the review is next.", Detail: " The coder fixed the lint. ",
		Worries: []string{"The token s3cret\nshows in a log.", " "},
		ETA:     &Estimate{From: at.Add(12 * time.Minute), To: at.Add(20 * time.Minute), Basis: "two review rounds"}, Confidence: ConfidenceMedium}
	second := Status{Time: at.Add(time.Hour), Headline: "Waiting for a person.", Confidence: ConfidenceLow}
	for _, s := range []Status{first, second} {
		if err := f.AppendStatus(s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.Statuses()
	if err != nil {
		t.Fatal(err)
	}
	want := []Status{
		{Time: at, Headline: "Tests pass; the review is next.", Detail: "The coder fixed the lint.",
			Worries: []string{"The token [env.TOKEN] shows in a log."}, ETA: first.ETA, Confidence: ConfidenceMedium},
		second,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("statuses\n%+v\nwant\n%+v", got, want)
	}
}

func TestAStatusIsChecked(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for name, s := range map[string]Status{
		"no headline":        {Headline: " \n", Confidence: ConfidenceHigh},
		"unknown confidence": {Headline: "h", Confidence: "certain"},
		"half an estimate":   {Headline: "h", Confidence: ConfidenceHigh, ETA: &Estimate{From: at}},
		"estimate backwards": {Headline: "h", Confidence: ConfidenceHigh, ETA: &Estimate{From: at, To: at.Add(-time.Minute)}},
	} {
		if err := open(t).AppendStatus(s); err == nil {
			t.Errorf("%s: appended", name)
		}
	}
}

// An entry of kind status round-trips through the journal, its secret
// hidden, and one with no update, or a bad one, is refused.
func TestAStatusEntryRoundTrips(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") })
	turn, err := f.NewTurn(TurnStatus)
	if err != nil {
		t.Fatal(err)
	}
	j, err := f.Journal(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	s := Status{Time: at, Headline: "Review is next.", Worries: []string{"s3cret"}, Confidence: ConfidenceHigh,
		ETA: &Estimate{From: at, To: at.Add(time.Hour), Basis: "past runs"}}
	if err := j.Append(Entry{Kind: EntryStatus, Time: at, Status: &s}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Entry{{Kind: EntryStatus}, {Kind: EntryStatus, Status: &Status{Headline: "h"}}} {
		if err := j.Append(bad); err == nil {
			t.Errorf("%+v appended", bad)
		}
	}
	got, _, err := j.Since(0)
	hidden := s
	hidden.Worries = []string{"[env.TOKEN]"}
	if err != nil || len(got) != 1 || !reflect.DeepEqual(*got[0].Status, hidden) {
		t.Errorf("entries %+v, %v", got, err)
	}
}
