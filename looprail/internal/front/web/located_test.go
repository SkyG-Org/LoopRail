package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
)

func TestTheRunFolderAndCheckpointReachThePageAbsolute(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	w.Located(filepath.Join(".looprail", "runs", "r1"))
	b, err := json.Marshal(w.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Run struct {
			Dir        string `json:"dir"`
			Checkpoint string `json:"checkpoint"`
		} `json:"run"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wd, ".looprail", "runs", "r1")
	if m.Run.Dir != dir || m.Run.Checkpoint != filepath.Join(dir, "checkpoint.json") {
		t.Fatalf("run folder %q, checkpoint %q", m.Run.Dir, m.Run.Checkpoint)
	}
}
