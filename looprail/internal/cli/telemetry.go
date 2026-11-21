package cli

import (
	"bytes"
	"fmt"
	"io"

	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

const telemetryUsage = "looprail telemetry <off|on|status|show>"

// telemetryCmd turns telemetry off or on, or shows its state or its queue.
// Run records nothing for it, so show prints the queue as it stands.
func telemetryCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("telemetry", stderr)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	sub := ""
	if len(pos) == 1 {
		sub = pos[0]
	}
	switch sub {
	case "off", "on":
		if err := telemetry.SetEnabled(sub == "on"); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 1
		}
		st := telemetry.Status()
		if sub == "on" && !st.On {
			fmt.Fprintf(stdout, "Telemetry is still off: %s.\n", switchText(st.Switch))
			return 0
		}
		fmt.Fprintln(stdout, stateLine(st))
		return 0
	case "status":
		st := telemetry.Status()
		fmt.Fprintln(stdout, stateLine(st))
		fmt.Fprintf(stdout, "Switch: %s (%s)\n", st.Switch, switchText(st.Switch))
		id := st.ID
		if id == "" {
			id = "none yet"
		}
		fmt.Fprintf(stdout, "ID: %s\n", id)
		return 0
	case "show":
		batch := telemetry.Batch()
		if !bytes.HasSuffix(batch, []byte("\n")) {
			batch = append(batch, '\n')
		}
		stdout.Write(batch)
		return 0
	}
	fmt.Fprintf(stderr, "looprail: usage: %s\n", telemetryUsage)
	return 2
}

func stateLine(st telemetry.State) string {
	if st.On {
		return "Telemetry is on."
	}
	return "Telemetry is off."
}

// switchText says what a switch means.
func switchText(sw telemetry.Switch) string {
	switch sw {
	case telemetry.SwitchDefault:
		return "nothing turns it off"
	case telemetry.SwitchVersion:
		return "this build is not a release, and only releases send"
	case telemetry.SwitchEnv:
		return telemetry.EnvTelemetry + " turns it off"
	case telemetry.SwitchDoNotTrack:
		return telemetry.EnvDoNotTrack + " turns it off"
	case telemetry.SwitchConfig:
		return "looprail telemetry off turned it off, in ~/.looprail/telemetry/config.json"
	case telemetry.SwitchDisabledVersion:
		return "the collector turned it off for this version"
	case telemetry.SwitchNoHome:
		return "there is no home folder to keep its files in"
	case telemetry.SwitchTestBinary:
		return "this is a test binary with no " + telemetry.EnvURL
	}
	return string(sw)
}
