package flow

import (
	"context"
	"errors"
	"testing"
)

func TestDecideWithNoCheckpoint(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name  string
		cfg   Config
		fails bool
	}{
		{"continue", Config{Dir: dir, Mode: Continue}, true},
		{"continue unattended", Config{Dir: dir, Mode: Continue, Unattended: true}, true},
		{"continue a child", Config{Dir: dir, Mode: Continue, child: true}, false},
		{"ask", Config{Dir: dir, Mode: Ask}, false},
		{"fresh", Config{Dir: dir, Mode: Fresh}, false},
	} {
		cp, err := decide(context.Background(), c.cfg)
		if cp != nil {
			t.Errorf("%s: continues from %+v", c.name, cp)
		}
		var setup *SetupError
		if !c.fails {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		want := dir + " has no checkpoint to continue from: drop --continue, or use --fresh to start over"
		if !errors.As(err, &setup) || err.Error() != want {
			t.Errorf("%s: error %v, want the SetupError %q", c.name, err, want)
		}
	}
}
