// Package icons holds the run's status icons: the bot's cap and eye in
// another outline and colour while the run goes or waits for a person, and
// once it passed, failed, was cancelled or was interrupted. The live page
// shows them in its tab, and the desktop notifier on a notification.
package icons

import (
	"embed"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

//go:embed running.svg waiting.svg passed.svg failed.svg cancelled.svg interrupted.svg
var files embed.FS

// The icons' names.
const (
	Running     = "running"
	Waiting     = "waiting"
	Passed      = events.EndPassed
	Failed      = events.EndFailed
	Cancelled   = events.EndCancelled
	Interrupted = events.EndInterrupted
)

// Names are the icons' names.
var Names = []string{Running, Waiting, Passed, Failed, Cancelled, Interrupted}

// SVG is the icon name's SVG, or nil for no such icon.
func SVG(name string) []byte {
	b, err := files.ReadFile(name + ".svg")
	if err != nil {
		return nil
	}
	return b
}
