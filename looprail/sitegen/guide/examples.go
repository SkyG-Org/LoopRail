package guide

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// examplesDir is the folder of the example looprails, from the checkout's
// top folder.
const examplesDir = "docs/examples"

// fileRE is a line of a guide that shows a file: <div data-file="path"></div>,
// the path relative to the guide, as a link of it is.
var fileRE = regexp.MustCompile(`(?m)^<div data-file="([^"]+)"></div>$`)

// showFiles fills each data-file line of text, the guide at source from the
// checkout's top folder root, with the file it names as a fenced code block,
// its language from its extension. A line that names a file outside
// docs/examples/, or one that is not there, fails, naming the guide.
func showFiles(root, source, text string) (string, error) {
	var errs []string
	out := fileRE.ReplaceAllStringFunc(text, func(line string) string {
		name := fileRE.FindStringSubmatch(line)[1]
		to := path.Join(path.Dir(source), name)
		if !strings.HasPrefix(to, examplesDir+"/") {
			errs = append(errs, fmt.Sprintf("%s: %s: shows a file outside %s/", source, name, examplesDir))
			return line
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(to)))
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %s: %v", source, name, err))
			return line
		}
		return codeFence(path.Ext(name), strings.TrimRight(string(b), "\n"))
	})
	if len(errs) > 0 {
		return "", fmt.Errorf("guide: %s", strings.Join(errs, "\n"))
	}
	return out, nil
}

var backticks = regexp.MustCompile("`{3,}")

// codeFence is body as a fenced code block in the language of ext, its fence
// longer than any run of backticks in body.
func codeFence(ext, body string) string {
	fence := "```"
	for _, run := range backticks.FindAllString(body, -1) {
		if len(run) >= len(fence) {
			fence = strings.Repeat("`", len(run)+1)
		}
	}
	lang := strings.TrimPrefix(ext, ".")
	if lang == "md" {
		lang = "markdown"
	}
	return fence + lang + "\n" + body + "\n" + fence
}

// loadExamples loads every looprail of docs/examples/ with its briefs, as
// looprail validate does, so the guides never show one that fails.
func loadExamples(root string) error {
	dir := filepath.Join(root, filepath.FromSlash(examplesDir))
	paths, err := filepath.Glob(filepath.Join(dir, "*", "*.toml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("guide: %s holds no looprail", examplesDir)
	}
	for _, p := range paths {
		if _, err := spec.Load(p); err != nil {
			rel, _ := filepath.Rel(root, p)
			return fmt.Errorf("guide: the example %s does not load:\n%w", filepath.ToSlash(rel), err)
		}
	}
	return nil
}
