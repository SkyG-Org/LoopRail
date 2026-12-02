// Package icons holds the run's status icons: the bot's cap and eye in
// another outline and colour while the run goes, waits for a person, passed
// or failed. The live page shows them in its tab, and the desktop notifier
// on a notification.
package icons

import "embed"

//go:embed running.svg waiting.svg passed.svg failed.svg
var files embed.FS

// The icons' names.
const (
	Running = "running"
	Waiting = "waiting"
	Passed  = "passed"
	Failed  = "failed"
)

// Names are the icons' names.
var Names = []string{Running, Waiting, Passed, Failed}

// SVG is the icon name's SVG, or nil for no such icon.
func SVG(name string) []byte {
	b, err := files.ReadFile(name + ".svg")
	if err != nil {
		return nil
	}
	return b
}
