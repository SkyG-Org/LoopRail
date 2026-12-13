package optools

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type osProcessesIn struct {
	Pattern string `json:"pattern,omitempty" jsonschema:"Only the processes whose command line matches this regular expression (RE2 syntax, as Go reads it); every process by default."`
	Offset  int    `json:"offset,omitempty" jsonschema:"How many processes to pass over, 0 by default."`
	Max     int    `json:"max,omitempty" jsonschema:"The most processes to return: 50 by default, at most 200."`
}

type osWhichIn struct {
	Name string `json:"name" jsonschema:"A program's name, as a command names it, such as go or node."`
}

func (s *Server) osTools() []tool {
	return []tool{
		{"os.processes", typed(s.osProcesses),
			"The processes running on this machine: each one's id, parent's id, age in seconds and command line, with secrets hidden. Never their environment. Changes nothing."},
		{"os.resources", typed(s.osResources),
			"The disk space and inodes free where the working, run and temp folders are, the memory free and the load. Changes nothing."},
		{"os.which", typed(s.osWhich),
			"Where a program is on the run's PATH: every match, through its symlinks, and for a few well-known tools, such as git, go, node and python3, the first line of its --version. Runs nothing else."},
		{"os.env_names", typed(s.osEnvNames),
			"The names of the run's environment variables, sorted. Never their values. Changes nothing."},
	}
}

type processView struct {
	PID     int    `json:"pid"`
	PPID    int    `json:"ppid"`
	Age     int64  `json:"age_seconds"`
	Command string `json:"command"`
}

type processesOut struct {
	Processes []processView `json:"processes"`
	Total     int           `json:"total"`
	Next      int           `json:"next_offset,omitempty"`
	More      string        `json:"more,omitempty"`
}

func (s *Server) osProcesses(ctx context.Context, in osProcessesIn) (any, error) {
	var re *regexp.Regexp
	if in.Pattern != "" {
		if len(in.Pattern) > maxPattern {
			return nil, fmt.Errorf("pattern is at most %d bytes", maxPattern)
		}
		var err error
		if re, err = regexp.Compile(in.Pattern); err != nil {
			return nil, fmt.Errorf("pattern: %w", err)
		}
	}
	list := procProcesses
	if runtime.GOOS != "linux" {
		list = psProcesses
	}
	all, err := list(ctx)
	if err != nil {
		return nil, err
	}
	// The pattern matches the command line with its secrets hidden, so it
	// cannot tell what they are.
	for i := range all {
		all[i].Command = redact.Text(all[i].Command, s.hide)
	}
	all = slices.DeleteFunc(all, func(p processView) bool { return re != nil && !re.MatchString(p.Command) })
	slices.SortFunc(all, func(a, b processView) int { return cmp.Compare(a.PID, b.PID) })
	page, next, more, err := pageItems(all, in.Offset, in.Max, Name("os.processes"), "processes", func(_ int, p processView) processView {
		p.Command = text.ClipBytes(p.Command, maxLineBytes, text.CutBytes)
		return p
	})
	if err != nil {
		return nil, err
	}
	return processesOut{Processes: page, Total: len(all), Next: next, More: more}, nil
}

// clockTicks is how many ticks a second /proc counts a process's start in:
// USER_HZ, which is 100 on every Linux looprail runs on.
const clockTicks = 100

// procProcesses reads the processes from /proc. A process that ends while
// it reads is left out.
func procProcesses(context.Context) ([]processView, error) {
	boot, err := bootTime()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	var out []processView
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		// The command's name, in parentheses, may hold spaces and
		// parentheses itself, so the fields are those after the last ).
		end := bytes.LastIndexByte(stat, ')')
		start := bytes.IndexByte(stat, '(')
		if end < 0 || start < 0 {
			continue
		}
		f := strings.Fields(string(stat[end+1:]))
		if len(f) < 20 {
			continue
		}
		p := processView{PID: pid}
		p.PPID, _ = strconv.Atoi(f[1])
		if ticks, err := strconv.ParseInt(f[19], 10, 64); err == nil {
			p.Age = max(now-(boot+ticks/clockTicks), 0)
		}
		cmdline, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if len(cmdline) == 0 {
			args = []string{"[" + string(stat[start+1:end]) + "]"}
		}
		p.Command = strings.Join(hideArgs(args), " ")
		out = append(out, p)
	}
	return out, nil
}

func bootTime() (int64, error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
	}
	return 0, errors.New("/proc/stat holds no boot time")
}

// psProcesses reads the processes from ps, where there is no /proc.
func psProcesses(ctx context.Context) ([]processView, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,etime=,args=")
	out := &capped{max: maxGitBytes}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	var list []processView
	for line := range strings.Lines(out.buf.String()) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		list = append(list, processView{PID: pid, PPID: ppid, Age: elapsed(f[2]), Command: strings.Join(hideArgs(f[3:]), " ")})
	}
	return list, nil
}

// elapsed reads ps's etime, [[dd-]hh:]mm:ss, as seconds.
func elapsed(etime string) int64 {
	days, rest, ok := strings.Cut(etime, "-")
	if !ok {
		days, rest = "0", etime
	}
	d, _ := strconv.ParseInt(days, 10, 64)
	var secs int64
	for part := range strings.SplitSeq(rest, ":") {
		n, _ := strconv.ParseInt(part, 10, 64)
		secs = secs*60 + n
	}
	return d*86400 + secs
}

// secretFlag is an option whose name says its value is a secret.
var secretFlag = regexp.MustCompile(`(?i)^--?[a-z0-9_.-]*(key|token|secret|passw|credential|auth)[a-z0-9_.-]*$`)

// hideArgs hides the argument after an option whose name says it is a
// secret, as --token abc. An option with its value after =, and the other
// shapes of a secret, are hidden as every result is.
func hideArgs(args []string) []string {
	for i := 1; i < len(args); i++ {
		if secretFlag.MatchString(args[i-1]) && !strings.HasPrefix(args[i], "-") {
			args[i] = redact.Mark
		}
	}
	return args
}

type diskView struct {
	Folder     string `json:"folder"`
	Path       string `json:"path"`
	Size       uint64 `json:"size"`
	Free       uint64 `json:"free"`
	Inodes     uint64 `json:"inodes"`
	InodesFree uint64 `json:"inodes_free"`
}

type memoryView struct {
	Total     uint64 `json:"total"`
	Available uint64 `json:"available"`
	SwapTotal uint64 `json:"swap_total"`
	SwapFree  uint64 `json:"swap_free"`
}

type resourcesOut struct {
	Disks  []diskView  `json:"disks"`
	Memory *memoryView `json:"memory,omitempty"`
	// Load is the load average over 1, 5 and 15 minutes.
	Load []float64 `json:"load,omitempty"`
	CPUs int       `json:"cpus"`
	Note string    `json:"note,omitempty"`
}

func (s *Server) osResources(context.Context, struct{}) (any, error) {
	out := resourcesOut{Disks: []diskView{}, CPUs: runtime.NumCPU()}
	folders := []struct{ name, path string }{{"working folder", s.project}, {"run folder", s.runDir}, {"temp folder", os.TempDir()}}
	for _, f := range folders {
		var st unix.Statfs_t
		if f.path == "" || unix.Statfs(f.path, &st) != nil {
			continue
		}
		bsize := uint64(st.Bsize)
		out.Disks = append(out.Disks, diskView{Folder: f.name, Path: f.path, Size: uint64(st.Blocks) * bsize, Free: uint64(st.Bavail) * bsize,
			Inodes: uint64(st.Files), InodesFree: uint64(st.Ffree)})
	}
	out.Memory = memInfo()
	out.Load = loadAvg()
	if out.Memory == nil || out.Load == nil {
		out.Note = "memory and load are read from /proc, which this machine does not have"
	}
	return out, nil
}

// memInfo is the memory /proc/meminfo gives, in bytes, nil without it.
func memInfo() *memoryView {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var m memoryView
	fields := map[string]*uint64{"MemTotal": &m.Total, "MemAvailable": &m.Available, "SwapTotal": &m.SwapTotal, "SwapFree": &m.SwapFree}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if p := fields[name]; ok && p != nil {
			kb, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64)
			*p = kb << 10
		}
	}
	return &m
}

// loadAvg is the load average /proc/loadavg gives, nil without it.
func loadAvg() []float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return nil
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return nil
	}
	var out []float64
	for _, v := range f[:3] {
		n, _ := strconv.ParseFloat(v, 64)
		out = append(out, n)
	}
	return out
}

// versionArgs are the tools os.which asks for their version, and how. No
// other program is ever run.
var versionArgs = map[string][]string{
	"git": {"--version"}, "go": {"version"}, "node": {"--version"}, "npm": {"--version"}, "pnpm": {"--version"},
	"yarn": {"--version"}, "deno": {"--version"}, "bun": {"--version"}, "python": {"--version"}, "python3": {"--version"},
	"pip": {"--version"}, "pip3": {"--version"}, "nix": {"--version"}, "rg": {"--version"}, "cargo": {"--version"},
	"rustc": {"--version"}, "make": {"--version"}, "cmake": {"--version"}, "gcc": {"--version"}, "clang": {"--version"},
	"java": {"--version"}, "javac": {"--version"}, "docker": {"--version"}, "gh": {"--version"}, "jq": {"--version"},
	"looprail": {"--version"},
}

const (
	versionTimeout = 5 * time.Second
	maxWhich       = 10
)

var programName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)

type whichView struct {
	Path     string `json:"path"`
	Resolved string `json:"resolved,omitempty"`
	Version  string `json:"version,omitempty"`
}

type whichOut struct {
	Name    string      `json:"name"`
	Matches []whichView `json:"matches"`
	Note    string      `json:"note,omitempty"`
}

func (s *Server) osWhich(ctx context.Context, in osWhichIn) (any, error) {
	if len(in.Name) > 100 || !programName.MatchString(in.Name) {
		return nil, fmt.Errorf("%q is no program's name", in.Name)
	}
	out := whichOut{Name: in.Name, Matches: []whichView{}}
	seen := map[string]bool{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) || seen[dir] {
			continue
		}
		seen[dir] = true
		p := filepath.Join(dir, in.Name)
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		v := whichView{Path: p}
		if real, err := filepath.EvalSymlinks(p); err == nil && real != p {
			v.Resolved = real
		}
		if args, ok := versionArgs[in.Name]; ok {
			v.Version = version(ctx, p, args)
		}
		out.Matches = append(out.Matches, v)
		if len(out.Matches) == maxWhich {
			break
		}
	}
	if len(out.Matches) == 0 {
		out.Note = fmt.Sprintf("no %s on the run's PATH", in.Name)
	}
	return out, nil
}

// version is the first line program prints for args, "" when it prints
// nothing within versionTimeout.
func version(ctx context.Context, program string, args []string) string {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.WaitDelay = time.Second
	out := &capped{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = out, out
	_ = cmd.Run()
	for line := range strings.Lines(out.buf.String()) {
		if line = strings.TrimSpace(line); line != "" {
			return text.ClipBytes(line, 200, text.CutBytes)
		}
	}
	return ""
}

type envNamesOut struct {
	Names []string `json:"names"`
}

func (s *Server) osEnvNames(context.Context, struct{}) (any, error) {
	var names []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return envNamesOut{Names: slices.Compact(names)}, nil
}
