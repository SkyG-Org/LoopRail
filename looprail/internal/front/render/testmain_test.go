package render

import (
	"os"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

func TestMain(m *testing.M) { os.Exit(browsertest.Run(m)) }
