package spec

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// Tmpdir is one entry of [config.tmpdirs]: a temp folder of the run, named
// by an environment variable, as LRP-0034 specifies.
type Tmpdir struct {
	MaxSize string `toml:"max_size"`
	OnFull  string `toml:"on_full"`
	Share   *bool  `toml:"share"`
}

// The values of on_full.
const (
	OnFullEvict = "evict"
	OnFullFail  = "fail"
)

// OnFulls lists the values of on_full.
var OnFulls = []string{OnFullEvict, OnFullFail}

// SizePattern is what max_size must match: a number, which may have a
// fraction, then a unit, with no space.
const SizePattern = `^[0-9]+(\.[0-9]+)?(B|KB|MB|GB|TB|KiB|MiB|GiB|TiB)$`

var (
	sizeRe    = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([A-Za-z]+)$`)
	sizeUnits = map[string]float64{
		"B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12,
		"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40,
	}
)

// ParseSize reads a max_size into bytes. It fails on a missing or unknown
// unit, a space, and a size below one byte.
func ParseSize(s string) (int64, bool) {
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	unit, ok := sizeUnits[m[2]]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	bytes := n * unit
	if bytes < 1 || bytes >= math.MaxInt64 {
		return 0, false
	}
	return int64(bytes), true
}

// Bytes is the entry's max_size in bytes, or 0 for no limit.
func (t Tmpdir) Bytes() int64 {
	n, _ := ParseSize(t.MaxSize)
	return n
}

// Evicts tells whether an entry over its limit evicts files, rather than
// failing the step.
func (t Tmpdir) Evicts() bool { return t.OnFull != OnFullFail }

// Shared tells whether the steps of child looprails see the folder.
func (t Tmpdir) Shared() bool { return t.Share == nil || *t.Share }

// TmpdirNames lists the names of [config.tmpdirs] in sorted order.
func (c Config) TmpdirNames() []string { return sortedKeys(c.Tmpdirs) }

func (v *validator) tmpdirs() {
	for _, name := range sortedKeys(v.f.Config.Tmpdirs) {
		t := v.f.Config.Tmpdirs[name]
		field := "config.tmpdirs." + tmpl.QuoteName(name)
		switch {
		case !envName.MatchString(name):
			v.add(field, ruleTmpdirName)
		case EnvReserved(name):
			v.add(field, ruleTmpdirReserved, name, strings.Join(ReservedEnv, ", "), ReservedEnvPrefix)
		}
		if t.MaxSize != "" {
			if _, ok := ParseSize(t.MaxSize); !ok {
				v.add(field+".max_size", ruleTmpdirMaxSize, t.MaxSize)
			}
		}
		switch {
		case t.OnFull != "" && t.OnFull != OnFullEvict && t.OnFull != OnFullFail:
			v.add(field+".on_full", ruleTmpdirOnFull, t.OnFull)
		case t.OnFull != "" && t.MaxSize == "":
			v.add(field+".on_full", ruleTmpdirOnFullSize)
		}
	}
}
