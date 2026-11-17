package std

import (
	"bytes"
	"strings"
	"testing"
)

func TestProtocolCoversEveryWireField(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) == 0 {
		t.Fatal("no messages")
	}
	seen := map[string]int{}
	for _, m := range msgs {
		seen[m.Direction+" "+m.Name]++
		if m.Example == "" || m.When == "" || len(m.Fields) == 0 {
			t.Errorf("%s %s is incomplete", m.Direction, m.Name)
		}
	}
	for _, name := range []string{"event inputs", "event error", "event checkpoint", "event step", "event question", "event limits", "event done", "reply inputs", "reply continue", "reply answer"} {
		if seen[name] != 1 {
			t.Errorf("%s appears %d times", name, seen[name])
		}
	}
}

func TestProtocolRepliesAreAccepted(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var in bytes.Buffer
	for _, m := range msgs {
		if m.Direction == "reply" {
			in.WriteString(strings.ReplaceAll(m.Example, "\n", ""))
			in.WriteByte('\n')
		}
	}
	var out bytes.Buffer
	s := New(&in, &out)
	<-s.eof
	if strings.Contains(out.String(), "not a JSON object") || strings.Contains(out.String(), "expected inputs") {
		t.Fatalf("a documented reply was refused:\n%s", out.String())
	}
}
