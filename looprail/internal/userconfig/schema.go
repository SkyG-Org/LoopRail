// Package userconfig is a person's own LoopRail settings, in one file,
// ~/.looprail/config.toml: its path, its schema, loading it with where each
// value came from, the check that only its owner can read and write it,
// the move of the older JSON files into it, and locked atomic writes. The
// features read their settings through it, and none keeps a file of its
// own. The guide's Configuration page, site/mds/configuration.md, says what
// a person sees.
package userconfig

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Type is the TOML type of a setting.
type Type string

// The types.
const (
	Bool   Type = "bool"
	String Type = "string"
	Int    Type = "int"
)

// The environment variables the settings name, beyond the features' own.
const (
	EnvDoNotTrack = "DO_NOT_TRACK"
	EnvTelemetry  = "LOOPRAIL_TELEMETRY"
	EnvUpdate     = "LOOPRAIL_UPDATE_CHECK"
	EnvRunDir     = "LOOPRAIL_RUN_DIR"
	EnvFirstPage  = "LOOPRAIL_WEB_FIRST_PAGE"
)

// The pages web.first_page names: the one run --web and runs status --web
// serve at the page's address, and open.
const (
	FirstPageSimple = "simple"
	FirstPageExpert = "expert"
)

// Key is one setting of the file.
type Key struct {
	// Name is section.key, as the file and looprail config name it.
	Name string `json:"key"`
	Type Type   `json:"type"`
	// Default is the built-in value, as a person reads it.
	Default string `json:"default"`
	// Doc says what the setting does, in one line.
	Doc string `json:"doc"`
	// Env is the environment variable that outranks the file, if any.
	Env string `json:"env,omitempty"`
	// Flag is the flag that outranks the environment, if any.
	Flag string `json:"flag,omitempty"`
	// check refuses a value of the right type the setting cannot take.
	check func(any) error
	// setCheck refuses a value looprail config set will not write, though
	// a file that already holds it still loads.
	setCheck func(any) error
}

// Section is the table of the file the key is in.
func (k Key) Section() string {
	s, _, _ := strings.Cut(k.Name, ".")
	return s
}

// Field is the key's name in its table.
func (k Key) Field() string {
	_, f, _ := strings.Cut(k.Name, ".")
	return f
}

// Keys are every setting of the file, in the order the file and looprail
// config list them.
var Keys = buildKeys()

func buildKeys() []Key {
	keys := []Key{
		{Name: "telemetry.enabled", Type: Bool, Default: "true", Env: EnvTelemetry,
			Doc: "Anonymous usage counts from release builds. LOOPRAIL_TELEMETRY=off or DO_NOT_TRACK=1 also turn it off; nothing turns it on over a false here."},
		{Name: "notify.enabled", Type: Bool, Default: "true", Env: notify.EnvNotify, Flag: "--no-notify",
			Doc: "Desktop notifications and the notify command, when a run needs you, fails or ends."},
		{Name: "notify.events", Type: String, Default: "default", Env: notify.EnvNotify, Flag: "--notify",
			Doc: "The events that notify: keys and the groups needs-input, error and done, comma-separated, with default, all and -key.", check: checkEvents, setCheck: checkEventsSet},
		{Name: "notify.detail", Type: Bool, Default: "false",
			Doc: "Add the first line of the question or the error to the notification."},
		{Name: "notify.command", Type: String, Default: "none", Env: notify.EnvNotifyCommand, Flag: "--notify-command",
			Doc: "A command run with sh -c for each notification, with the event as JSON on stdin.", setCheck: checkCommandSet},
		{Name: "update.check", Type: Bool, Default: "true", Env: EnvUpdate,
			Doc: "Ask GitHub at most once a day whether a newer release is out. DO_NOT_TRACK=1 also turns it off."},
		{Name: "run.dir", Type: String, Default: "each project's own runs folder", Env: EnvRunDir,
			Doc: "One runs folder for every project; ~ is your home.", check: checkDir},
		{Name: "web.first_page", Type: String, Default: FirstPageSimple, Env: EnvFirstPage,
			Doc: "The page run --web and runs status --web open first: simple or expert. Each page links to the other.", check: checkFirstPage},
		{Name: KeyThemeMode, Type: String, Default: ThemeModes[0],
			Doc: "The mode of the run pages: auto follows the device, or light or dark. Their Theme dialog sets it.", check: oneOf(ThemeModes)},
		{Name: KeyThemeStyle, Type: String, Default: ThemeStyles[0],
			Doc: "The style of the run pages, one of their eleven palettes: " + list(ThemeStyles) + ". Their Theme dialog sets it.", check: oneOf(ThemeStyles)},
		{Name: KeyColorVision, Type: String, Default: ColorVisions[0],
			Doc: "The colour vision the run pages move the kind and state colours apart for: none, protanopia, deuteranopia or tritanopia. Their Theme dialog sets it.", check: oneOf(ColorVisions)},
	}
	keys = append(keys, genKeys()...)
	defaults := spec.DefaultKindLimits(runtime.NumCPU())
	for _, kind := range spec.KindLimitKeys {
		def := strconv.Itoa(defaults[kind])
		switch kind {
		case spec.KindLimitShell:
			def = "10 per CPU"
		case spec.KindLimitScript:
			def = "4 per CPU"
		}
		keys = append(keys, Key{Name: "global_limits." + kind, Type: Int, Default: def, Flag: "--kind-limit " + kind + "=N",
			Doc: "How many " + kind + " steps run at once, across every run in this home.", check: checkLimit})
	}
	return append(keys, featureKeys()...)
}

// envOnly are the settings only the environment sets, by the names a
// person may try in the file.
var envOnly = map[string]string{
	"models":        "LOOPRAIL_MODELS",
	"mcp_servers":   "LOOPRAIL_MCP_SERVERS",
	"telemetry.url": "LOOPRAIL_TELEMETRY_URL",
	"update.url":    "LOOPRAIL_UPDATE_URL",
}

// Lookup is the key name names.
func Lookup(name string) (Key, bool) {
	i := slices.IndexFunc(Keys, func(k Key) bool { return k.Name == name })
	if i < 0 {
		return Key{}, false
	}
	return Keys[i], true
}

// Names are the names of every key.
func Names() []string {
	out := make([]string, len(Keys))
	for i, k := range Keys {
		out[i] = k.Name
	}
	return out
}

// Sections are the tables of the file, in order.
func Sections() []string {
	var out []string
	for _, k := range Keys {
		if !slices.Contains(out, k.Section()) {
			out = append(out, k.Section())
		}
	}
	// A retired flag still loads, so the table stays while only retired
	// ones are left.
	if hasFlags() && !slices.Contains(out, FeaturesSection) {
		out = append(out, FeaturesSection)
	}
	return out
}

// UnknownKey says that name is no setting, and what to use instead: the
// environment variable of an env-only setting, how to remove a retired
// flag, or the nearest key.
func UnknownKey(name string) error {
	if line, ok := Retired(name); ok {
		return errors.New(line)
	}
	lower := strings.ToLower(name)
	for key, env := range envOnly {
		if lower == key || strings.EqualFold(name, env) {
			return fmt.Errorf("%s is set only by the environment variable %s, never in the file", name, env)
		}
	}
	if near := nearest(name); near != "" {
		return fmt.Errorf("%s is not a setting; did you mean %s?", name, near)
	}
	return fmt.Errorf("%s is not a setting; looprail config list shows them all", name)
}

// nearest is the key closest to name, when one is close enough to be a
// slip.
func nearest(name string) string {
	best, bestDist := "", 3
	for _, k := range Keys {
		for _, cand := range []string{k.Name, k.Field()} {
			if d := distance(strings.ToLower(name), cand); d < bestDist {
				best, bestDist = k.Name, d
			}
		}
	}
	return best
}

// distance is the edit distance of a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// Parse reads text, as looprail config set gets it, as a value of k. It
// also refuses the values only a set refuses, which a file may still hold.
func (k Key) Parse(text string) (any, error) {
	var v any
	switch k.Type {
	case Bool:
		b, ok := ParseBool(text)
		if !ok {
			return nil, fmt.Errorf("%s takes true or false, not %q", k.Name, text)
		}
		v = b
	case Int:
		n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s takes a whole number, not %q", k.Name, text)
		}
		v = n
	default:
		v = text
	}
	if err := k.Check(v); err != nil {
		return nil, err
	}
	if k.setCheck != nil {
		if err := k.setCheck(v); err != nil {
			return nil, fmt.Errorf("%s: %w", k.Name, err)
		}
	}
	return v, nil
}

// Check says why v, of the key's type, is no value of k.
func (k Key) Check(v any) error {
	if !k.typeOK(v) {
		return fmt.Errorf("%s takes %s, not %s", k.Name, article(k.Type), tomlType(v))
	}
	if k.check != nil {
		if err := k.check(v); err != nil {
			return fmt.Errorf("%s: %w", k.Name, err)
		}
	}
	return nil
}

func (k Key) typeOK(v any) bool {
	switch v.(type) {
	case bool:
		return k.Type == Bool
	case string:
		return k.Type == String
	case int64:
		return k.Type == Int
	}
	return false
}

func article(t Type) string {
	switch t {
	case Bool:
		return "true or false"
	case Int:
		return "a whole number"
	}
	return "a string"
}

func tomlType(v any) string {
	switch v.(type) {
	case bool:
		return "a boolean"
	case string:
		return "a string"
	case int64:
		return "an integer"
	case float64:
		return "a float"
	case map[string]any:
		return "a table"
	case []any, []map[string]any:
		return "an array"
	}
	return fmt.Sprintf("a %T", v)
}

// ParseBool reads the words a person writes for a boolean.
func ParseBool(text string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "true", "on", "yes", "1":
		return true, true
	case "false", "off", "no", "0":
		return false, true
	}
	return false, false
}

func checkEvents(v any) error {
	_, err := notify.ParseList(v.(string))
	return err
}

// checkEventsSet refuses a list that names nothing, which would turn
// notifications off unseen.
func checkEventsSet(v any) error {
	blank := func(r rune) bool { return r == ',' || unicode.IsSpace(r) }
	if strings.TrimFunc(v.(string), blank) == "" {
		return fmt.Errorf("the list is empty; use looprail config unset notify.events for the default events, or looprail notify off")
	}
	return nil
}

func checkCommandSet(v any) error {
	if strings.TrimSpace(v.(string)) == "" {
		return fmt.Errorf("the command is empty; use looprail config unset notify.command to take it away")
	}
	return nil
}

func checkDir(v any) error {
	if strings.TrimSpace(v.(string)) == "" {
		return fmt.Errorf("the folder is empty; unset it for each project's own runs folder")
	}
	return nil
}

// checkFirstPage takes the two page names exactly as they are written, so
// the file and config get never hold another spelling of either.
func checkFirstPage(v any) error {
	switch v.(string) {
	case FirstPageSimple, FirstPageExpert:
		return nil
	}
	return fmt.Errorf("takes %s or %s, not %q", FirstPageSimple, FirstPageExpert, v)
}

// oneOf takes the values exactly as they are written, and refuses any
// other naming them.
func oneOf(values []string) func(any) error {
	return func(v any) error {
		if slices.Contains(values, v.(string)) {
			return nil
		}
		return fmt.Errorf("takes %s, not %q", list(values), v)
	}
}

// list is values as a person reads them: a, b or c.
func list(values []string) string {
	if len(values) < 2 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " or " + values[len(values)-1]
}

func checkLimit(v any) error {
	if v.(int64) < 1 {
		return fmt.Errorf("%d is not a whole number of at least 1", v)
	}
	return nil
}

// Format is v as looprail config prints it.
func Format(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(v)
}
