package cli

import (
	"os"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func waitFile(t testing.TB, path string) {
	t.Helper()
	waitfor.WaitFor(t, path+" to appear", func() bool {
		_, err := os.Stat(path)
		return err == nil
	})
}
