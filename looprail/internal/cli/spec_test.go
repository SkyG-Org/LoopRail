package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/LoopRail/looprail/lrinfo"
)

// TestSpecMatchesTheCommittedFiles fails when SPEC.md or
// looprail.schema.json is stale: run the generator from looprail/.
func TestSpecMatchesTheCommittedFiles(t *testing.T) {
	for _, tt := range []struct {
		args []string
		file string
	}{
		{[]string{"spec"}, specdoc.MarkdownFile},
		{[]string{"spec", "--json"}, specdoc.SchemaFile},
	} {
		var out, errOut bytes.Buffer
		if code := Run(context.Background(), tt.args, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("%v: exit %d: %s", tt.args, code, errOut.String())
		}
		want, err := os.ReadFile(filepath.Join("..", "..", tt.file))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), want) {
			t.Errorf("%v differs from %s; run %s from looprail/", tt.args, tt.file, specdoc.Generator)
		}
	}
}

// nbot's nbot://looprails/spec resource and get_looprail_file_spec tool
// serve lrinfo.Spec, so it must be what `looprail spec` prints.
func TestSpecIsWhatNbotServes(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run(context.Background(), []string{"spec"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	want, err := lrinfo.Spec()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatal("looprail spec differs from lrinfo.Spec, which nbot serves")
	}
}

func TestSpecUsage(t *testing.T) {
	for args, want := range map[string]string{"--yaml": "looprail help spec", "--json x": "looprail spec [--json]", "json": "looprail spec [--json]"} {
		var errOut bytes.Buffer
		if code := Run(context.Background(), append([]string{"spec"}, strings.Fields(args)...), strings.NewReader(""), io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), want) {
			t.Errorf("%v: exit %d, %q", args, code, errOut.String())
		}
	}
}
