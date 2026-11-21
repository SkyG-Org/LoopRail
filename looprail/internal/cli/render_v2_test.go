package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// v2Marks are on the V2 page and nowhere on the classic one.
var v2Marks = []string{`id="theme-toggle"`, `<section class="railhost"`, `<ol class="stepdata" hidden>`}

func TestRenderV2DrawsTheNewDesign(t *testing.T) {
	file := renderPage(t, "--v2", writeRenderLooprail(t))
	selfContainedV2(t, file)
	folder := renderPage(t, "--v2", writeRenderFolder(t))
	selfContainedV2(t, folder)
	for _, want := range v2Marks {
		if !strings.Contains(file, want) || !strings.Contains(folder, want) {
			t.Errorf("render --v2 draws no %s", want)
		}
	}
	if !strings.Contains(folder, `<div class="lrpick" id="lrpick" hidden>`) || strings.Contains(file, `<div class="lrpick" id="lrpick"`) {
		t.Error("the chooser is not on the folder's page alone")
	}
	// The V2 page draws no graph, as the classic one does.
	for _, page := range []string{file, folder} {
		if strings.Contains(page, `<svg class="flow"`) || strings.Contains(page, `data-mode="graph"`) {
			t.Error("render --v2 still draws the graph")
		}
	}
	classic := renderPage(t, writeRenderFolder(t))
	if !strings.Contains(classic, `<svg class="flow"`) {
		t.Error("render without --v2 draws no graph")
	}
	for _, mark := range v2Marks {
		if strings.Contains(classic, mark) {
			t.Errorf("render without --v2 draws %s", mark)
		}
	}
}

// selfContainedV2 checks the V2 page as selfContained does the classic
// one: it carries two inline scripts, the theme's in the head and the
// page's, and reaches nothing outside itself.
func selfContainedV2(t *testing.T, page string) {
	t.Helper()
	if got := strings.Count(page, "<script"); got != 2 || strings.Count(page, "<script>") != 2 {
		t.Errorf("the page has %d scripts, want two inline scripts", got)
	}
	selfContained(t, strings.Replace(regexp.MustCompile(`(?s)<script>.*?</script>`).ReplaceAllString(page, ""), "<head>", "<head><script>document.documentElement</script>", 1))
}

func TestRenderV2WritesTheFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "page.html")
	wf := writeRenderLooprail(t)
	code, stdout, errOut := runCLI(t, "render", "--v2", "--out", out, wf)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(stdout, "wrote "+out) {
		t.Errorf("stdout %q does not name the file", stdout)
	}
	page, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(page, []byte(renderPage(t, "--v2", wf))) {
		t.Error("--v2 --out writes another page than --v2 --raw prints")
	}
	if code, _, _ := runCLI(t, "render", "--v2", "--raw", "--out", out, wf); code != 2 {
		t.Errorf("--v2 with both --raw and --out exits %d", code)
	}
}
