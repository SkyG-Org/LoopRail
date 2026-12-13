package events

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/examples.golden.jsonl")

// Every line's example marshals to the bytes it did, so a change to a
// type the examples hold changes no line a reader gets.
func TestTheExamplesMarshalToTheirGoldenBytes(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	for _, m := range msgs {
		got.WriteString(m.Direction + " " + m.Name + "\t" + m.Example + "\n")
	}
	golden := filepath.Join("testdata", "examples.golden.jsonl")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("the examples marshal to\n%s\nwant\n%s", got.Bytes(), want)
	}
}
