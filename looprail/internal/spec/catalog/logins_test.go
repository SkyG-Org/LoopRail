package catalog

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
)

func TestTheListMarksTheLooprailsThatNeedALogin(t *testing.T) {
	project := t.TempDir()
	dir := LooprailsDir(project)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	server := func(url string) string {
		return "\n[mcp-servers.tracker]\nurl = \"" + url + "\"\nauth = { type = \"oauth\" }\n\n[[step.find]]\nkind = \"mcp\"\ndescription = \"Finds.\"\nserver = \"tracker\"\ntool = \"search\"\n"
	}
	top := func(name string) string { return "[metadata]\nspec_version = \"1.2.6\"\nname = \"" + name + "\"\n" }
	files := map[string]string{
		"kept.toml":    top("kept") + server("https://kept.example.com/mcp"),
		"needed.toml":  top("needed") + server("https://needed.example.com/mcp"),
		"inputs.toml":  top("inputs") + "\n[inputs.static]\nhost = { description = \"H.\", schema = { type = \"string\" } }\n" + server("https://{{ inputs.host }}/mcp"),
		"plain.toml":   top("plain") + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\n",
		"parent.toml":  top("parent") + "\n[[step.child]]\nkind = \"looprail\"\ndescription = \"Runs it.\"\nlooprail = \".agents/looprails/needed.toml\"\n",
		"nokeyed.toml": top("nokeyed") + server("{{ env.LOOPRAIL_TEST_UNSET }}"),
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store := mcpauth.Store{Dir: filepath.Join(t.TempDir(), "auth")}
	kept := mcpauth.Server{URL: "https://kept.example.com/mcp"}
	if err := store.Save(kept.Key(), &mcpauth.Grant{URL: kept.URL, Token: mcpauth.Token{Access: "a", Expiry: time.Now().Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	res, err := List(project, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	res.Logins(store, func(string) (string, bool) { return "", false })
	if len(res.Looprails) != len(files) {
		t.Fatalf("listed %d looprails, want %d", len(res.Looprails), len(files))
	}
	want := map[string]string{"kept": LoginSignedIn, "needed": LoginNeeded, "inputs": LoginMayNeed, "plain": "", "parent": LoginNeeded, "nokeyed": LoginMayNeed}
	for _, l := range res.Looprails {
		if l.Errors != nil {
			t.Fatalf("%s: %v", l.File, l.Errors)
		}
		if l.Login != want[l.Name] {
			t.Errorf("%s: login %q, want %q (%+v)", l.Name, l.Login, want[l.Name], l.Servers)
		}
		if l.Name == "parent" && (len(l.Servers) != 1 || l.Servers[0].Step != "child" || l.Servers[0].URL != "https://needed.example.com/mcp") {
			t.Errorf("parent's servers %+v", l.Servers)
		}
	}
	// A grant signed in to for the server with some inputs, as a sign-in
	// from the list leaves, clears its mark; kept's grant, which an address
	// the inputs give could match, does not.
	given := mcpauth.Server{URL: "https://issues.example.com/mcp", Written: "https://{{ inputs.host }}/mcp\n"}
	if err := store.Save(given.Key(), &mcpauth.Grant{URL: given.URL, Written: []string{given.Written}, Token: mcpauth.Token{Access: "g", Expiry: time.Now().Add(time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	res.Logins(store, func(string) (string, bool) { return "", false })
	for _, l := range res.Looprails {
		if l.Name == "inputs" && l.Login != LoginSignedIn {
			t.Errorf("with a grant for an address the inputs give, inputs is %q", l.Login)
		}
	}
}
