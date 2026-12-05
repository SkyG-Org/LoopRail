package telemetry

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// Switch names what decided whether telemetry is on.
type Switch string

// The switches, in the order they are checked. The first that holds turns
// telemetry off; SwitchDefault means none did.
const (
	SwitchDefault         Switch = "default"
	SwitchVersion         Switch = "version"
	SwitchEnv             Switch = EnvTelemetry
	SwitchDoNotTrack      Switch = EnvDoNotTrack
	SwitchConfig          Switch = "config"
	SwitchDisabledVersion Switch = "disabled_version"
	SwitchNoHome          Switch = "home"
	SwitchTestBinary      Switch = "test_binary"
)

// State is what Status reports.
type State struct {
	On     bool   `json:"on"`
	Switch Switch `json:"switch"`
	ID     string `json:"id,omitempty"`
}

type settings struct {
	State
	dir      string
	version  string
	endpoint string
}

// config is telemetry's state file. Off is a copy of telemetry.enabled in the
// config file, kept for an older looprail, and Migrated says the config
// file holds it.
type config struct {
	Off             bool   `json:"off,omitempty"`
	Migrated        bool   `json:"migrated,omitempty"`
	DisabledVersion string `json:"disabled_version,omitempty"`
	NoticeShown     bool   `json:"notice_shown,omitempty"`
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// Dir is the folder that holds telemetry's files.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(home); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("home %s is not a folder", home)
	}
	return filepath.Join(home, ".looprail", "telemetry"), nil
}

func (c *client) state() settings {
	s := settings{version: c.getVersion()}
	off := func(sw Switch) settings {
		s.Switch = sw
		return s
	}
	if releaseVersion(s.version) == "" {
		return off(SwitchVersion)
	}
	if envOff(os.Getenv(EnvTelemetry)) {
		return off(SwitchEnv)
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv(EnvDoNotTrack))); v == "1" || v == "true" {
		return off(SwitchDoNotTrack)
	}
	dir, err := Dir()
	if err != nil {
		return off(SwitchNoHome)
	}
	s.dir = dir
	// The config file, or an older telemetry file not yet moved into it,
	// turns telemetry off; one that cannot be used keeps it off.
	f, err := userconfig.Load(homeOf(dir))
	if err != nil {
		return off(SwitchConfig)
	}
	if on, ok := f.Bool("telemetry.enabled"); ok && !on {
		return off(SwitchConfig)
	}
	if cfg, err := readConfig(dir); err == nil && cfg.DisabledVersion == s.version {
		return off(SwitchDisabledVersion)
	}
	s.endpoint = os.Getenv(EnvURL)
	if s.endpoint == "" {
		if testing.Testing() {
			return off(SwitchTestBinary)
		}
		s.endpoint = Endpoint
	}
	s.On = true
	s.Switch = SwitchDefault
	return s
}

func releaseVersion(v string) string {
	v = strings.TrimSpace(v)
	core, _, _ := strings.Cut(v, "+")
	if v == "" || v == devVersion || strings.HasSuffix(core, devSuffix) || strings.HasSuffix(v, "-dirty") {
		return ""
	}
	return v
}

func envOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false":
		return true
	}
	return false
}

func (c *client) status() (st State) {
	defer func() {
		if recover() != nil {
			st = State{Switch: SwitchNoHome}
		}
	}()
	s := c.state()
	st = s.State
	if dir, err := Dir(); err == nil {
		st.ID = readID(dir)
	}
	return st
}

// setEnabled writes telemetry.enabled to the config file, which keeps the
// copy in the state file for an older looprail.
func (c *client) setEnabled(on bool) error {
	dir, err := Dir()
	if err != nil {
		return fmt.Errorf("find telemetry's folder: %w", err)
	}
	_, err = userconfig.Update(homeOf(dir), func(e *userconfig.Editor) error { return e.Set("telemetry.enabled", on) })
	return err
}

// homeOf is the home of telemetry's folder, ~/.looprail/telemetry.
func homeOf(dir string) string { return filepath.Dir(filepath.Dir(dir)) }

func configPath(dir string) string { return filepath.Join(dir, "config.json") }

func idPath(dir string) string { return filepath.Join(dir, "id") }

// readConfig reads config.json. A missing file is the default; a malformed
// one is an error, which keeps telemetry off rather than guess.
func readConfig(dir string) (config, error) {
	var cfg config
	data, err := os.ReadFile(configPath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return config{}, err
	}
	return cfg, nil
}

// updateConfig changes config.json under the config file's lock, which the
// move into the config file and its setter hold when they rewrite it, so
// neither loses the other's change.
func updateConfig(dir string, change func(*config)) error {
	unlock, err := userconfig.Lock(homeOf(dir))
	if err != nil {
		return err
	}
	defer unlock()
	cfg, _ := readConfig(dir)
	change(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(dir, configPath(dir), append(data, '\n'))
}

func readID(dir string) string {
	data, err := os.ReadFile(idPath(dir))
	if err != nil {
		return ""
	}
	if id := strings.TrimSpace(string(data)); uuidPattern.MatchString(id) {
		return id
	}
	return ""
}

// ensureID returns the install's ID, making it on first use. A link, not a
// rename, publishes a new one, so two processes making it at once agree.
func ensureID(dir string) (string, error) {
	if id := readID(dir); id != "" {
		return id, nil
	}
	id, err := newUUID()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := writeTemp(dir, "id.*.tmp", []byte(id+"\n"))
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	err = os.Link(tmp, idPath(dir))
	if errors.Is(err, fs.ErrExist) {
		if existing := readID(dir); existing != "" {
			return existing, nil
		}
	}
	if err != nil {
		if err := os.Rename(tmp, idPath(dir)); err != nil {
			return "", err
		}
	}
	return id, nil
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func writeTemp(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// writeFile replaces path whole, so a reader never sees half a file.
func writeFile(dir, path string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := writeTemp(dir, filepath.Base(path)+".*.tmp", data)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
