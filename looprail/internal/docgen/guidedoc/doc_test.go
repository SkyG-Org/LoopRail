package guidedoc

import (
	"bytes"
	"os"
	"testing"
)

func TestGeneratedGuideIsCurrent(t *testing.T) {
	t.Chdir("../../..")
	files, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v; run go run ./cmd/looprail-gen from looprail/", path, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date: run go run ./cmd/looprail-gen from looprail/", path)
		}
	}
}
