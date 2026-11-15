package main

import (
	"os"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

func waitFile(t testing.TB, path string) {
	t.Helper()
	waitfor.WaitFor(t, path+" to appear", func() bool {
		_, err := os.Stat(path)
		return err == nil
	})
}
