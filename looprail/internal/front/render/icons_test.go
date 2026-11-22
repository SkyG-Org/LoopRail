package render

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

func TestEveryKindHasAnIcon(t *testing.T) {
	for _, kind := range spec.Kinds {
		if !strings.Contains(v2.Template, `<symbol id="`+iconID(kind)+`"`) {
			t.Errorf("the page has no icon for the kind %s", kind)
		}
	}
}
