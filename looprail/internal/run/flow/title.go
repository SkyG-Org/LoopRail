package flow

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// TitleFront is a Front that takes the title a person gives the top run:
// SetTitler gives it the function that keeps one, or nil once the run
// takes none, and PersonTitle tells it the person's title that stands, ""
// once none does.
type TitleFront interface {
	SetTitler(set func(title string) error)
	PersonTitle(title string)
}

// personTitles keeps the titles a person gives the top run, cleaned and
// with the run's secrets hidden as the operator's are, in the run's record
// and on its front end.
type personTitles struct {
	rec   *rundir.Record
	hide  func(string) string
	front TitleFront
}

// keepTitles takes up the title a person gave the run in dir before, which
// a resume keeps, and hands front the function that keeps a new one. It
// returns what takes it back once the run ends.
func keepTitles(dir string, f *spec.File, rec *rundir.Record, front Front) func() {
	tf, _ := front.(TitleFront)
	if title, err := rundir.PersonTitle(dir); err == nil && title != "" {
		rec.PersonTitle(title)
		if tf != nil {
			tf.PersonTitle(title)
		}
	}
	if tf == nil {
		return func() {}
	}
	p := &personTitles{rec: rec, hide: secretsOf(f), front: tf}
	tf.SetTitler(p.set)
	return func() { tf.SetTitler(nil) }
}

func (p *personTitles) set(title string) error {
	title = operator.HideTitle(title, p.hide)
	if err := p.rec.PersonTitle(title); err != nil {
		return err
	}
	p.front.PersonTitle(title)
	return nil
}

// secretsOf hides the values of the variables the steps of f take as
// {{ env.<NAME> }}, nil for no file.
func secretsOf(f *spec.File) func(string) string {
	if f == nil {
		return nil
	}
	return kinds.HideEnv(slices.Collect(maps.Keys(kinds.SecretEnv(f))))
}

// TitleEnded keeps the title a person gives the run in dir that ended,
// which no runner holds, cleaned as the runner cleans one, with the
// secrets of the run's looprail hidden. When that looprail no longer loads,
// its secrets cannot be hidden, so it keeps nothing and returns an error. An
// empty title clears it. It returns the title in force.
func TitleEnded(dir, title string) (string, error) {
	st, err := rundir.Read(dir)
	if err != nil {
		return "", err
	}
	var f *spec.File
	if path := st.File; path != "" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(st.Project, path)
		}
		if f, err = spec.Load(path); err != nil {
			return "", fmt.Errorf("the run's looprail %s no longer loads, so its secrets cannot be hidden in a title: %w", path, err)
		}
	}
	st, err = rundir.SetPersonTitle(dir, operator.HideTitle(title, secretsOf(f)))
	if err != nil {
		return "", err
	}
	shown, _ := st.ShownTitle()
	return shown, nil
}
