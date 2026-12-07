package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// How much the looprail completer reads: the names of at most
// looprailReads files, until looprailDeadline has passed. File names cost
// no read and are always offered.
const (
	looprailReads    = 64
	looprailDeadline = 150 * time.Millisecond
)

// values completes a value of node n by its kind, with pos the positional
// arguments typed before it.
type values struct {
	env environ
	n   *node
	pos []string
}

// flagValue completes the value of n's flag name.
func (at values) flagValue(c *completion, name string) {
	if v, ok := at.n.values[name]; ok {
		at.complete(c, v.complete, v.choices)
	}
}

// complete adds the candidates of kind, whose fixed choices are choices.
func (at values) complete(c *completion, kind completeKind, choices []string) {
	switch kind {
	case completeChoices:
		for _, v := range choices {
			c.add(v, "")
		}
	case completeSettingKey:
		for _, name := range userconfig.Names() {
			k, _ := userconfig.Lookup(name)
			c.add(name, k.Doc)
		}
	case completeSettingValue:
		at.settingValue(c)
	case completeLooprail:
		completeLooprails(at.env, c)
	case completeRunID:
		completeRunIDs(c)
	case completeSpecPage:
		for _, p := range specdoc.List() {
			c.add(p.Name, p.Summary)
		}
	case completeNotifyEvent:
		completeNotifyEvents(c)
	case completeFile:
		c.offer = offerFiles
	case completeFolder:
		c.offer = offerFolders
	}
}

// settingValue completes the value of the setting the positional argument
// of the setting key kind names: true or false for a boolean, the events
// for notify.events.
func (at values) settingValue(c *completion) {
	i := slices.IndexFunc(at.n.arguments, func(a argument) bool { return a.complete == completeSettingKey })
	if i < 0 || i >= len(at.pos) {
		return
	}
	k, ok := userconfig.Lookup(at.pos[i])
	switch {
	case !ok:
	case k.Type == userconfig.Bool:
		c.add("true", "")
		c.add("false", "")
	case k.Name == "notify.events":
		completeNotifyEvents(c)
	}
}

// completeNotifyEvents completes the last of a comma-separated list of
// events, each of which a - turns off.
func completeNotifyEvents(c *completion) {
	head := c.cur[:strings.LastIndex(c.cur, ",")+1]
	off := ""
	if strings.HasPrefix(c.cur[len(head):], "-") {
		off = "-"
	}
	for _, w := range notifyWords() {
		if off == "" || w != "default" && w != "all" {
			c.add(head+off+w, "")
		}
	}
}

// completeRunIDs offers the runs, newest first, each described by its
// state.
func completeRunIDs(c *completion) {
	runs, _ := listRuns(".")
	for _, r := range runs {
		c.add(r.Run, r.State)
	}
}

// completeLooprails offers the looprails run finds by a bare name: the file
// names and the [metadata] names of the looprail files directly in the
// project's .agents/looprails, then in the home's. A word that is a path,
// or -, gets no names. The shell offers files as well.
func completeLooprails(env environ, c *completion) {
	c.offer = offerFiles
	ext := strings.ToLower(filepath.Ext(c.cur))
	if c.cur == "-" || strings.ContainsAny(c.cur, `/\`) || ext == ".toml" || ext == ".json" {
		return
	}
	dir := env.wd
	if dir == "" {
		dir = "."
	}
	home, _ := env.home()
	places := catalog.Places(dir, home)
	if home == "" {
		places = places[:1]
	}
	type match struct{ scope, file string }
	var names []string
	found := map[string][]match{}
	add := func(name string, m match) {
		if found[name] == nil {
			names = append(names, name)
		}
		if !slices.Contains(found[name], m) {
			found[name] = append(found[name], m)
		}
	}
	reads, deadline := 0, time.Now().Add(looprailDeadline)
	for _, p := range places {
		files, err := catalog.Files(p.Dir)
		if err != nil {
			continue
		}
		for _, file := range files {
			m := match{p.Scope, file}
			add(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), m)
			if reads < looprailReads && time.Now().Before(deadline) {
				reads++
				add(catalog.NameOf(file), m)
			}
		}
	}
	for _, name := range names {
		ms := found[name]
		if len(ms) == 1 {
			c.add(name, scopeName(ms[0].scope)+": "+looprailPath(env, dir, home, ms[0].file))
			continue
		}
		var scopes []string
		for _, m := range ms {
			if s := scopeName(m.scope); !slices.Contains(scopes, s) {
				scopes = append(scopes, s)
			}
		}
		c.add(name, fmt.Sprintf("%s: %d files, run asks which", strings.Join(scopes, " and "), len(ms)))
	}
}

// scopeName is how completion names a scope: project or home.
func scopeName(scope string) string {
	if scope == catalog.ScopeGlobal {
		return "home"
	}
	return scope
}

// looprailPath is file as a person reads it: under the project relative to it,
// under the home after ~.
func looprailPath(env environ, dir, home, file string) string {
	if abs, err := env.abs(dir); err == nil {
		if rel, err := filepath.Rel(abs, file); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	if home != "" {
		if rel, err := filepath.Rel(home, file); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return file
}
