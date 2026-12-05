package web2

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// The page's script is ts/page.ts compiled, in strict mode, as
//
//	tsc -p looprail/internal/front/web2/ts
//
// writes it to assets/page.js, which the binary embeds, so a go build needs
// no node. The test fails when the committed script is not what the
// TypeScript compiles to.
func TestTheScriptIsBuiltFromItsTypeScript(t *testing.T) {
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("tsc not found; nix develop provides it")
		}
		t.Skip("tsc not found; run the test in nix develop")
	}
	out := t.TempDir()
	if b, err := exec.Command(tsc, "-p", "ts", "--outDir", out).CombinedOutput(); err != nil {
		t.Fatalf("tsc: %v\n%s", err, b)
	}
	built, err := os.ReadFile(filepath.Join(out, "page.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(built, []byte(read("page.js"))) {
		t.Error("assets/page.js is not what ts/page.ts compiles to: run tsc -p looprail/internal/front/web2/ts")
	}
	if entries, _ := os.ReadDir(out); len(entries) != 1 {
		t.Errorf("tsc wrote %d files, want page.js alone", len(entries))
	}
}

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

// Each field of the events events.d.ts declares is a field of front/events,
// so the page's types say what the protocol does.
func TestEventTypesMatchTheProtocol(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("ts", "events.d.ts"))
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
