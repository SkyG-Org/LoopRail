package simple

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// protocolTypes are the event types events.d.ts declares, by their name
// there.
var protocolTypes = map[string]any{
	"DesignTake": events.DesignTake{}, "DesignStep": events.DesignStep{}, "Design": events.Design{},
	"Step": events.Step{}, "Option": events.Option{}, "Failure": events.Failure{}, "Question": events.Question{},
	"Limit": events.Limit{}, "Limits": events.Limits{}, "Run": events.Run{}, "Done": events.Done{},
}

var (
	tsInterface = regexp.MustCompile(`(?s)interface (\w+) \{(.*?)\n  \}`)
	tsField     = regexp.MustCompile(`(?m)^\s+(\w+)\??:`)
)

// Each field of the events events.d.ts declares is a field of protocol/events,
// so the page's types say what the protocol does.
func TestEventTypesMatchTheProtocol(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "ts", "common", "events.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range tsInterface.FindAllStringSubmatch(string(src), -1) {
		goType, ok := protocolTypes[m[1]]
		if !ok {
			t.Errorf("events.d.ts declares %s, which protocolTypes does not name", m[1])
			continue
		}
		seen[m[1]] = true
		keys := jsonKeys(reflect.TypeOf(goType))
		for _, f := range tsField.FindAllStringSubmatch(m[2], -1) {
			if !keys[f[1]] {
				t.Errorf("%s.%s is no field of events.%T", m[1], f[1], goType)
			}
		}
	}
	for name := range protocolTypes {
		if !seen[name] {
			t.Errorf("events.d.ts declares no %s", name)
		}
	}
}

func jsonKeys(t reflect.Type) map[string]bool {
	keys := map[string]bool{}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			for k := range jsonKeys(f.Type) {
				keys[k] = true
			}
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		keys[name] = true
	}
	return keys
}
