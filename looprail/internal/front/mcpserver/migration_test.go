package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

const unversionedText = "name = \"old\"\ndescription = \"An old file.\"\n\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n"

func (h *aliasHarness) call(name string, args map[string]any) (string, bool) {
	h.t.Helper()
	res, err := h.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		h.t.Fatal(err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

func lastSection(s string) string {
	i := strings.LastIndex(s, "## Next\n")
	if i < 0 {
		return ""
	}
	return s[i:]
}

func TestMigrationOfAnUnversionedFileIsTheFirstGuide(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", unversionedText)
	h := startAliases(t, project, t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{"file": ".agents/looprails/old.toml"})
	if isErr {
		t.Fatalf("error: %s", got)
	}
	for _, want := range []string{"from unversioned to " + spec.Version, "# Migrating to 0.1.0", "## What changed (to 0.1.0)", "[metadata]"} {
		if !strings.Contains(got, want) {
			t.Errorf("the answer has no %q:\n%s", want, got)
		}
	}
	if next := lastSection(got); !strings.Contains(next, "validate_looprail") {
		t.Errorf("Next is %q", next)
	}
}

func TestMigrationOfACurrentFileNeedsNoGuide(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "new.toml", looprailText("new", "A new file.", ""))
	h := startAliases(t, project, t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{"file": ".agents/looprails/new.toml"})
	if isErr || !strings.Contains(got, "needs no guide") || strings.Contains(got, "# Migrating to") {
		t.Fatalf("got %s", got)
	}
}

func TestMigrationOfANewerFileSaysToUpgrade(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "future.toml", "[metadata]\nspec_version = \"9.0.0\"\nname = \"future\"\n")
	h := startAliases(t, project, t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{"file": ".agents/looprails/future.toml"})
	if isErr || !strings.Contains(lastSection(got), "upgrade looprail") {
		t.Fatalf("got %s", got)
	}
}

func TestMigrationWithNoArgumentsIsTheIndex(t *testing.T) {
	h := startAliases(t, t.TempDir(), t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{})
	if isErr {
		t.Fatalf("error: %s", got)
	}
	for _, want := range []string{"# Migration guides", "| migrations/0.1.0 | unversioned | 0.1.0 | " + SpecURI + "/migrations/0.1.0 |", "## Next"} {
		if !strings.Contains(got, want) {
			t.Errorf("the index has no %q:\n%s", want, got)
		}
	}
}

func TestMigrationBetweenVersions(t *testing.T) {
	h := startAliases(t, t.TempDir(), t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{"from": "unversioned", "to": "0.1.0"})
	if isErr || !strings.Contains(got, "# Migrating to 0.1.0") {
		t.Fatalf("got %s", got)
	}
	got, isErr = h.call("get_looprail_migration", map[string]any{"from": "0.1.0"})
	if isErr || strings.Contains(got, "# Migrating to") || !strings.Contains(got, "no guide to apply") {
		t.Fatalf("got %s", got)
	}
}

func TestMigrationRefusesBadArguments(t *testing.T) {
	h := startAliases(t, t.TempDir(), t.TempDir(), false)
	for _, args := range []map[string]any{
		{"file": "x.toml", "from": "0.1.0"},
		{"to": "0.1.0"},
		{"from": "v0.1"},
		{"file": "missing.toml"},
	} {
		if got, isErr := h.call("get_looprail_migration", args); !isErr {
			t.Errorf("%v answered %s", args, got)
		}
	}
}

func TestValidateNamesTheMigrationOfAnUnversionedFile(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", unversionedText)
	writeLooprail(t, project, "new.toml", looprailText("new", "A new file.", ""))
	writeLooprail(t, project, "major.toml", "[metadata]\nspec_version = \"9.0.0\"\nname = \"major\"\n")
	h := startAliases(t, project, t.TempDir(), false)

	for _, file := range []string{"old.toml", "major.toml"} {
		got, _ := h.call("validate_looprail", map[string]any{"file": ".agents/looprails/" + file})
		if !strings.Contains(lastSection(got), `get_looprail_migration {"file":".agents/looprails/`+file+`"}`) {
			t.Errorf("validate_looprail of %s does not name the migration:\n%s", file, got)
		}
	}
	got, _ := h.call("validate_looprail", map[string]any{"file": ".agents/looprails/new.toml"})
	if strings.Contains(got, "get_looprail_migration") {
		t.Errorf("a current file is pointed at a migration:\n%s", got)
	}
}

func TestValidateReportsAnUnversionedFileWithOneError(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", unversionedText)
	h := startAliases(t, project, t.TempDir(), false)

	got, _ := h.call("validate_looprail", map[string]any{"file": ".agents/looprails/old.toml"})
	if !strings.Contains(got, "spec-unversioned") || !strings.Contains(got, "See migration 0.1.0") {
		t.Errorf("validate_looprail does not report spec-unversioned:\n%s", got)
	}
	if strings.Contains(got, "unknown field") {
		t.Errorf("validate_looprail reports more than spec-unversioned:\n%s", got)
	}
	if !strings.Contains(lastSection(got), "get_looprail_migration") {
		t.Errorf("validate_looprail does not point to get_looprail_migration:\n%s", got)
	}
}

func TestResourcesListTheMigrationsAndProposals(t *testing.T) {
	h := startAliases(t, t.TempDir(), t.TempDir(), false)
	res, err := h.sess.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, r := range res.Resources {
		listed[r.URI] = true
	}
	for _, uri := range []string{SpecURI + "/migrations/0.1.0", SpecURI + "/proposals/0000", SpecURI + "/proposals/0001"} {
		if !listed[uri] {
			t.Errorf("no resource %s", uri)
		}
	}
	read, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: SpecURI + "/migrations/0.1.0"})
	if err != nil || len(read.Contents) != 1 || !strings.Contains(read.Contents[0].Text, "# Migrating to 0.1.0") {
		t.Fatalf("read %v, %v", read, err)
	}
}
