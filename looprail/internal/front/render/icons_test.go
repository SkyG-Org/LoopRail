package render

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestEveryKindHasAnIcon(t *testing.T) {
	for _, kind := range spec.Kinds {
		if !strings.Contains(pageAssets.Template, `<symbol id="`+iconID(kind)+`"`) {
			t.Errorf("the page has no icon for the kind %s", kind)
		}
	}
}
