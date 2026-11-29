package rundir

import (
	"bytes"
	"testing"
)

func TestFormatOutputsPrintsEachValueWhole(t *testing.T) {
	var b bytes.Buffer
	FormatOutputs(&b, map[string]any{"url": "https://x/1", "files": []any{"a", "b"}, "report": "one\ntwo\n"})
	want := "Outputs:\n  files: [\"a\",\"b\"]\n  report:\n    one\n    two\n  url: https://x/1\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
	b.Reset()
	FormatOutputs(&b, nil)
	if b.Len() != 0 {
		t.Errorf("no outputs wrote %q", b.String())
	}
}

func TestStateRecordsItsOutputs(t *testing.T) {
	dir := t.TempDir() + "/run"
	rec, err := Open(dir, State{Looprail: "x"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.SetOutputs(map[string]any{"artifact": "out/app"})
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}
	st, err := Read(dir)
	if err != nil || st.Outputs["artifact"] != "out/app" {
		t.Errorf("read %v, %v, want the artifact output", st.Outputs, err)
	}
	var b bytes.Buffer
	Format(&b, st)
	if !bytes.Contains(b.Bytes(), []byte("  artifact: out/app")) {
		t.Errorf("status shows no outputs:\n%s", b.String())
	}
}
