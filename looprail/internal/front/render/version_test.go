package render

import (
	"strings"
	"testing"
)

func TestVersionBadge(t *testing.T) {
	for _, live := range []bool{false, true} {
		page, err := execute(&doc{Live: live})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page), "looprail "+Version+"</div>") {
			t.Fatal("missing executable version")
		}
	}
}
