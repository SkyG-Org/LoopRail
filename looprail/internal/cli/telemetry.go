package cli

import (
	"bytes"
	"flag"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

var exitsTelemetryWrite = []exitCode{
	{0, "Done."},
	{1, "It could not write its switch."},
	{2, "An argument or a flag was given, or the config file cannot be used."},
}

var exitsTelemetryRead = []exitCode{
	{0, "Done."},
	{2, "An argument or a flag was wrong, or the config file cannot be used."},
}

func init() {
	register(&node{
		name: "telemetry", group: "Setup", position: 70, quiet: true,
		summary: "Turn anonymous usage data off or on, or see what it sends", example: "looprail telemetry status",
		details: []string{
			"off and on turn it off or on, status says whether it is on and why, and show prints what it would send.",
			"None of them records anything, or sends the queue.",
		},
		exits: []exitCode{{2, "No action, or one that is not one of them, was named."}},
	})
	register(&node{
		name: "off", parent: "telemetry", position: 10,
		summary: "Turn anonymous usage data off", example: "looprail telemetry off",
		details: []string{
			"Writes telemetry.enabled = false to ~/.looprail/config.toml, as looprail config set does, until telemetry on turns it back on, and prints the resulting state.",
		},
		exits: exitsTelemetryWrite,
		run:   telemetryAction("telemetry off", nil, func(c *call, o *ui.Out, _ bool) int { return telemetrySwitch(c, o, false) }),
	})
	register(&node{
		name: "on", parent: "telemetry", position: 20,
		summary: "Turn anonymous usage data back on", example: "looprail telemetry on",
		details: []string{
			"Writes telemetry.enabled = true to ~/.looprail/config.toml, as looprail config set does, and prints the resulting state.",
			"It says when another switch, such as a dev build, LOOPRAIL_TELEMETRY=off or DO_NOT_TRACK=1, still keeps it off.",
		},
		exits: exitsTelemetryWrite,
		run:   telemetryAction("telemetry on", nil, func(c *call, o *ui.Out, _ bool) int { return telemetrySwitch(c, o, true) }),
	})
	register(&node{
		name: "status", parent: "telemetry", position: 30,
		summary: "Say whether anonymous usage data is on, and why", example: "looprail telemetry status --json",
		details: []string{
			"Prints whether it is on, which switch decided that, the install's ID and the config file.",
		},
		exits:  exitsTelemetryRead,
		output: outputOf[telemetryStatus],
		flags:  func(fs *flag.FlagSet) { telemetryStatusFlags(fs) },
		run:    telemetryAction("telemetry status", telemetryStatusFlags, telemetryStatusCmd),
	})
	register(&node{
		name: "show", parent: "telemetry", position: 40,
		summary: "Print the queued events as they would be sent", example: "looprail telemetry show",
		details: []string{
			"Prints the queue exactly as the next send would post it, a JSON array, and changes nothing of it.",
		},
		exits: exitsTelemetryRead,
		run: telemetryAction("telemetry show", nil, func(_ *call, o *ui.Out, _ bool) int {
			batch := telemetry.Batch()
			o.Line(string(bytes.TrimSuffix(batch, []byte("\n"))))
			return 0
		}),
	})
}

// telemetryStatusFlags registers the flags of telemetry status on fs.
func telemetryStatusFlags(fs *flag.FlagSet) (asJSON *bool) {
	return fs.Bool("json", false, "print the status as JSON")
}

// telemetryStatus is what telemetry status --json prints.
type telemetryStatus struct {
	On bool `json:"on"`
	// Switch is what decided: default, version, LOOPRAIL_TELEMETRY,
	// DO_NOT_TRACK, config, disabled_version, home or test_binary.
	Switch string `json:"switch"`
	// ID is the install's ID, empty until it first records.
	ID string `json:"id"`
	// File is the config file that holds telemetry.enabled.
	File string `json:"file"`
}

// telemetryAction is the run function of the telemetry action path names:
// it parses its flags, which flags registers when it is not nil, wants no
// argument, loads the config file and runs act, which draws on o, stdout.
// Its switch is telemetry.enabled of the config file. Run records nothing
// for it, so show prints the queue as it stands.
func telemetryAction(path string, flags func(*flag.FlagSet) *bool, act func(c *call, o *ui.Out, asJSON bool) int) func(*call) int {
	return func(c *call) int {
		fs := newFlags(path, c.stderr)
		asJSON := new(bool)
		if flags != nil {
			asJSON = flags(fs)
		}
		if _, ok := parseAction(c, fs, path, 0, 0); !ok {
			return 2
		}
		if _, ok := processSettings(c.stderr); !ok {
			return 2
		}
		return act(c, ui.New(c.stdout, c.env.get), *asJSON)
	}
}

// telemetrySwitch writes telemetry.enabled, and prints the state that
// follows.
func telemetrySwitch(c *call, o *ui.Out, on bool) int {
	if err := telemetry.SetEnabled(on); err != nil {
		printSettingsError(c.stderr, err)
		return settingsExit(err)
	}
	st := telemetry.Status()
	if on && !st.On {
		o.Line("Telemetry is still off: " + switchText(st.Switch) + ".")
		return 0
	}
	o.Line(stateLine(st))
	return 0
}

// telemetryStatusCmd prints whether telemetry is on, which switch decided,
// the install's ID and the config file.
func telemetryStatusCmd(_ *call, o *ui.Out, asJSON bool) int {
	st := telemetry.Status()
	if asJSON {
		return printJSON(o.W, telemetryStatus{On: st.On, Switch: string(st.Switch), ID: st.ID, File: userconfig.ShownPath}, 0)
	}
	id := st.ID
	if id == "" {
		id = "none yet"
	}
	o.Line(stateLine(st))
	o.KeyValues(
		ui.KV{Key: "Switch", Value: string(st.Switch) + " (" + switchText(st.Switch) + ")"},
		ui.KV{Key: "ID", Value: id},
		ui.KV{Key: "File", Value: userconfig.ShownPath},
	)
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
