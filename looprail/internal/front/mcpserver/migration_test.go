package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
)

// lastGuide is the version an updated file declares: that of the last
// migration guide, which may be below the current spec.
var lastGuide = migrate.Migrators()[len(migrate.Migrators())-1].To

const noMetadataText = "name = \"old\"\ndescription = \"An old file.\"\n\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n"

func (h *aliasHarness) call(name string, args map[string]any) (string, bool) {
	h.t.Helper()
	res, err := h.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		h.t.Fatal(err)
	}
	var b strings.Builder
	// A status answer's data, which this client gets as structured content
	// alone.
	if res.StructuredContent != nil {
		data, _ := json.Marshal(res.StructuredContent)
		b.Write(data)
	}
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

func TestMigrationOfAFileWithNoMetadataSaysToAddIt(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", noMetadataText)
	h := startAliases(t, project, t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{"file": ".agents/looprails/old.toml"})
	if !isErr || !strings.Contains(got, "has no [metadata]") || !strings.Contains(got, `spec_version = "`+spec.Version+`"`) {
		t.Fatalf("got %s", got)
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
	for _, want := range []string{"# Migration guides", "## Next"} {
		if !strings.Contains(got, want) {
			t.Errorf("the index has no %q:\n%s", want, got)
		}
	}
	// A guide may be written before the version it moves to ships, so the
	// index either lists the guides or says there are none.
	if !strings.Contains(got, "No version has a guide yet.") && !strings.Contains(got, "| Guide | From | To | Resource |") {
		t.Errorf("the index neither lists the guides nor says there are none:\n%s", got)
	}
}

func TestMigrationBetweenVersions(t *testing.T) {
	h := startAliases(t, t.TempDir(), t.TempDir(), false)

	got, isErr := h.call("get_looprail_migration", map[string]any{"from": spec.Version})
	if isErr || strings.Contains(got, "# Migrating to") || !strings.Contains(got, "no guide to apply") {
		t.Fatalf("got %s", got)
	}
	got, isErr = h.call("get_looprail_migration", map[string]any{"from": "1.0.0"})
	if isErr || !strings.Contains(got, "# Migrating to 1.1.0") || strings.Contains(got, "# Migrating to 1.0.0") {
		t.Fatalf("got %s", got)
	}
	got, isErr = h.call("get_looprail_migration", map[string]any{"from": "0.1.0"})
	if isErr || !strings.Contains(got, "# Migrating from 0.1.0 to "+spec.Version) || !strings.Contains(got, "# Migrating to 1.0.0") || !strings.Contains(got, "# Migrating to 1.1.0") {
		t.Fatalf("got %s", got)
	}
}

func TestMigrationRefusesBadArguments(t *testing.T) {
	h := startAliases(t, t.TempDir(), t.TempDir(), false)
	for _, args := range []map[string]any{
		{"file": "x.toml", "from": "0.1.0"},
		{"to": "0.1.0"},
		{"from": "v0.1"},
		{"from": "unversioned"},
		{"file": "missing.toml"},
	} {
		if got, isErr := h.call("get_looprail_migration", args); !isErr {
			t.Errorf("%v answered %s", args, got)
		}
	}
}

func TestValidateNamesTheMigrationOfAnOlderMajor(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", noMetadataText)
	writeLooprail(t, project, "new.toml", looprailText("new", "A new file.", ""))
	writeLooprail(t, project, "major.toml", "[metadata]\nspec_version = \"9.0.0\"\nname = \"major\"\n")
	h := startAliases(t, project, t.TempDir(), false)

	got, _ := h.call("validate_looprail", map[string]any{"file": ".agents/looprails/major.toml"})
	if !strings.Contains(lastSection(got), `get_looprail_migration {"file":".agents/looprails/major.toml"}`) {
		t.Errorf("validate_looprail of major.toml does not name the migration:\n%s", got)
	}
	if strings.Contains(got, "migrate_looprail") {
		t.Errorf("validate_looprail of a newer major names migrate_looprail:\n%s", got)
	}
	writeLooprail(t, project, "older.toml", oldText)
	got, _ = h.call("validate_looprail", map[string]any{"file": ".agents/looprails/older.toml"})
	if !strings.Contains(lastSection(got), `migrate_looprail {"file":".agents/looprails/older.toml"}`) {
		t.Errorf("validate_looprail of an older major does not name migrate_looprail:\n%s", got)
	}
	for _, file := range []string{"old.toml", "new.toml"} {
		got, _ := h.call("validate_looprail", map[string]any{"file": ".agents/looprails/" + file})
		if strings.Contains(got, "get_looprail_migration") {
			t.Errorf("%s is pointed at a migration:\n%s", file, got)
		}
	}
}

func TestValidateReportsAFileWithNoMetadataWithOneError(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", noMetadataText)
	h := startAliases(t, project, t.TempDir(), false)

	got, _ := h.call("validate_looprail", map[string]any{"file": ".agents/looprails/old.toml"})
	if !strings.Contains(got, "metadata-required") {
		t.Errorf("validate_looprail does not report metadata-required:\n%s", got)
	}
	if strings.Contains(got, "unknown field") {
		t.Errorf("validate_looprail reports more than metadata-required:\n%s", got)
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
	for _, uri := range []string{SpecURI + "/proposals/0000", SpecURI + "/proposals/0001"} {
		if !listed[uri] {
			t.Errorf("no resource %s", uri)
		}
	}
	read, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: SpecURI + "/proposals/0001"})
	if err != nil || len(read.Contents) != 1 || !strings.Contains(read.Contents[0].Text, "Spec versioning") {
		t.Fatalf("read %v, %v", read, err)
	}
}

const oldText = "[metadata]\nspec_version = \"0.10.0\"\nname = \"old\"\ndescription = \"An old file.\"\n\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n"

const oldProviderText = oldText + "\n[agents.coder]\nlifetime = \"step\"\n\n[[agents.coder.llm]]\nprovider = \"openai\"\nmodel = \"gpt\"\n"

// planSection is the part of an answer from its ## Plan to the heading of
// level 2 after it.
func planSection(s string) string {
	i := strings.Index(s, "## Plan\n")
	if i < 0 {
		return ""
	}
	rest := s[i+len("## Plan\n"):]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	return "## Plan\n" + rest
}

func TestMigrateShowsTheDiffThenWrites(t *testing.T) {
	project := t.TempDir()
	path := writeLooprail(t, project, "old.toml", oldText)
	h := startAliases(t, project, t.TempDir(), false)
	file := ".agents/looprails/old.toml"

	got, isErr := h.call("migrate_looprail", map[string]any{"file": file})
	if isErr || !strings.Contains(got, `+spec_version = "`+lastGuide+`"`) || !strings.Contains(lastSection(got), `migrate_looprail {"file":".agents/looprails/old.toml","write":true}`) {
		t.Fatalf("got %s", got)
	}
	if data, _ := os.ReadFile(path); string(data) != oldText {
		t.Fatalf("migrate_looprail without write changed the file:\n%s", data)
	}

	got, isErr = h.call("migrate_looprail", map[string]any{"file": file, "write": true})
	if isErr || !strings.Contains(lastSection(got), `validate_looprail {"file":".agents/looprails/old.toml"}`) {
		t.Fatalf("got %s", got)
	}
	if data, _ := os.ReadFile(path + ".0.10.0.bak"); string(data) != oldText {
		t.Errorf("no copy of the file as it was: %q", data)
	}
	if got, _ := h.call("validate_looprail", map[string]any{"file": file}); !strings.Contains(got, " is valid\n") {
		t.Errorf("the migrated file does not validate:\n%s", got)
	}
}

func TestMigrationAndMigrateReportTheSamePlan(t *testing.T) {
	project := t.TempDir()
	writeLooprail(t, project, "old.toml", oldProviderText)
	h := startAliases(t, project, t.TempDir(), false)
	file := ".agents/looprails/old.toml"

	guides, isErr := h.call("get_looprail_migration", map[string]any{"file": file})
	if isErr {
		t.Fatal(guides)
	}
	migrated, isErr := h.call("migrate_looprail", map[string]any{"file": file})
	if isErr {
		t.Fatal(migrated)
	}
	plan := planSection(guides)
	for _, want := range []string{"`spec-version` (step 1 of the 1.0.0 guide, automatic)", "line 14, `llm-removed-provider` (step 7 of the 1.0.0 guide, by hand)"} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan has no %q:\n%s", want, plan)
		}
	}
	if plan != planSection(migrated) {
		t.Errorf("get_looprail_migration's plan:\n%s\nmigrate_looprail's:\n%s", plan, planSection(migrated))
	}
	if !strings.Contains(lastSection(guides), `migrate_looprail {"file":".agents/looprails/old.toml"}`) {
		t.Errorf("the Next does not name migrate_looprail:\n%s", lastSection(guides))
	}
}

func TestStartRefusesAFileThatRunsAnOlderMajor(t *testing.T) {
	project := t.TempDir()
	path := writeLooprail(t, project, "old.toml", oldText)
	writeLooprail(t, project, "parent.toml", looprailText("parent", "Runs old.", "")+"\n[[step.child]]\nkind = \"looprail\"\ndescription = \"Runs old.\"\nlooprail = \".agents/looprails/old.toml\"\n")
	h := startAliases(t, project, t.TempDir(), false)

	for _, file := range []string{".agents/looprails/old.toml", ".agents/looprails/parent.toml"} {
		got, isErr := h.call("start_looprail", map[string]any{"file": file, "wait_seconds": 0})
		if !isErr || !strings.Contains(got, `migrate_looprail {"file":"`+file+`"}`) || !strings.Contains(got, "old.toml") {
			t.Errorf("start_looprail %s answered %s", file, got)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != oldText {
		t.Errorf("start_looprail changed the file:\n%s", data)
	}
	if got, _ := h.call("get_looprail_status", map[string]any{"wait_seconds": 0}); !strings.Contains(got, "owns no runs") {
		t.Errorf("a run started:\n%s", got)
	}
}
