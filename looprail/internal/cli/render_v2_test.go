package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v2Marks are on the Line page.
var v2Marks = []string{`id="theme-toggle"`, `<section class="railhost"`, `<ol class="stepdata" hidden>`}

func TestRenderV2DrawsTheNewDesign(t *testing.T) {
	file := renderPage(t, writeRenderLooprail(t))
	selfContained(t, file)
	folder := renderPage(t, writeRenderFolder(t))
	selfContained(t, folder)
	for _, want := range v2Marks {
		if !strings.Contains(file, want) || !strings.Contains(folder, want) {
			t.Errorf("render draws no %s", want)
		}
	}
	if !strings.Contains(folder, `<div class="lrpick" id="lrpick" hidden>`) || strings.Contains(file, `<div class="lrpick" id="lrpick"`) {
		t.Error("the chooser is not on the folder's page alone")
	}
	for _, page := range []string{file, folder} {
		if strings.Contains(page, `<svg class="flow"`) || strings.Contains(page, `data-mode="graph"`) {
			t.Error("render still draws the graph")
		}
	}
}

func TestRenderV2WritesTheFile(t *testing.T) {
	for _, target := range []string{writeRenderLooprail(t), writeRenderFolder(t)} {
		out := filepath.Join(t.TempDir(), "page.html")
		code, stdout, stderr := runCLI(t, "render", "--out", out, target)
		if code != 0 || !strings.Contains(stdout, "wrote "+out) {
			t.Fatalf("render --out: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		page, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(page, []byte(renderPage(t, target))) {
			t.Errorf("--out and --raw differ for %s", target)
		}
	}
}

func TestRenderV2RemovedFlags(t *testing.T) {
	for _, tc := range []struct{ command, flag string }{{"render", "v2"}, {"run", "web2"}, {"status", "web2"}} {
		code, _, stderr := runCLI(t, tc.command, "--"+tc.flag)
		if code != 2 || !strings.Contains(stderr, "flag provided but not defined: -"+tc.flag) {
			t.Errorf("%s --%s: exit %d, stderr %q", tc.command, tc.flag, code, stderr)
		}
	}
}
