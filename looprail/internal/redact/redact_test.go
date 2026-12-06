package redact

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact/redacttest"
)

func TestTextHidesEverySecret(t *testing.T) {
	exact := strings.NewReplacer(redacttest.SecretValue, "[env."+redacttest.SecretName+"]").Replace
	got := Text(redacttest.Fixture, exact)
	for _, v := range redacttest.Values {
		if strings.Contains(got, v) {
			t.Errorf("%q is still in:\n%s", v, got)
		}
	}
	for _, want := range []string{"RUN_SECRET=[env.RUN_SECRET]", "db_password = \"[redacted]\"", "API_TOKEN: [redacted]", "config:"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}

func TestLooksHidesAnAssignmentAfterAPath(t *testing.T) {
	got := Looks(`src/secrets.txt:10:db_password = "hunter2hunter2"`)
	if want := `src/secrets.txt:10:db_password = "[redacted]"`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLooksKeepsCode(t *testing.T) {
	for _, s := range []string{
		`apiKey := os.Getenv("API_KEY")`,
		`if token == expected {`,
		`key: value`,
		`TOKEN=${GITHUB_TOKEN}`,
		`secret = [env.SECRET]`,
		`keyboard layout`,
		`token = next(tokens)`,
	} {
		if got := Looks(s); got != s {
			t.Errorf("Looks(%q) = %q, want it unchanged", s, got)
		}
	}
}
