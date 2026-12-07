package cli

import (
	"bytes"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

func init() {
	register(&node{
		name: "telemetry", group: "Setup", position: 70, quiet: true, usage: "<off|on|status|show>",
		summary: "Turn anonymous usage data off or on, or see what it sends", example: "looprail telemetry status",
		details: []string{
			"off writes telemetry.enabled = false to ~/.looprail/config.toml until on turns it back on, and each prints the resulting state.",
			"on says when another switch, such as a dev build, LOOPRAIL_TELEMETRY=off or DO_NOT_TRACK=1, still keeps it off.",
			"status prints whether it is on, which switch decided that, the install's ID and the config file.",
			"show prints the queued events exactly as they would be sent.",
		},
		arguments: []argument{{name: "action", required: true, choices: []string{"off", "on", "status", "show"}, complete: completeChoices, about: "off or on turns telemetry off or on, status says whether it is on and why, and show prints the queued events."}},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write its switch."},
			{2, "The action or a flag was missing or wrong, or the config file cannot be used."},
		},
		run: func(c *call) int { return telemetryCmd(c.args, c.stdout, c.stderr) },
	})
}

// telemetryCmd turns telemetry off or on, or shows its state or its queue.
// Its switch is telemetry.enabled of the config file, which it writes as
// config set does. Run records nothing for it, so show prints the queue as
// it stands.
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
	case "off", "on", "status", "show":
	default:
		return usageError(stderr, "telemetry")
	}
	if _, ok := processSettings(stderr); !ok {
		return 2
	}
	switch sub {
	case "off", "on":
		if err := telemetry.SetEnabled(sub == "on"); err != nil {
			printSettingsError(stderr, err)
			return settingsExit(err)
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
		fmt.Fprintf(stdout, "File: %s\n", userconfig.ShownPath)
		return 0
	}
	batch := telemetry.Batch()
	if !bytes.HasSuffix(batch, []byte("\n")) {
		batch = append(batch, '\n')
	}
	stdout.Write(batch)
	return 0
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
		return "telemetry.enabled = false in " + userconfig.ShownPath + " turns it off, as looprail telemetry off writes it"
	case telemetry.SwitchDisabledVersion:
		return "the collector turned it off for this version"
	case telemetry.SwitchNoHome:
		return "there is no home folder to keep its files in"
	case telemetry.SwitchTestBinary:
		return "this is a test binary with no " + telemetry.EnvURL
	}
	return string(sw)
}
