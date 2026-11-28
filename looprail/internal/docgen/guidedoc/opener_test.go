package guidedoc

import (
	"os"
	"strings"
	"testing"
)

// README.md's opener, its first paragraph under the title and the logo, is
// the guide's lead.
func TestTheReadmesOpenerIsTheLead(t *testing.T) {
	t.Chdir("../../..")
	b, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for block := range strings.SplitSeq(string(b), "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" || strings.HasPrefix(block, "<img") || strings.HasPrefix(block, "# ") {
			continue
		}
		if strings.HasPrefix(block, "#") {
			t.Fatalf("README.md has no paragraph above %q", block)
		}
		if block != lead {
			t.Errorf("README.md's opener differs from lead in doc.go:\nREADME.md: %s\nlead:      %s", block, lead)
		}
		return
	}
	t.Fatal("README.md has no paragraph")
}
