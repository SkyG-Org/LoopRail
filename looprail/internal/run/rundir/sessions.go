package rundir

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// SessionsFile holds the ACP sessions of the run's "run" and "item" agents,
// by session key, so that a run that continues can load them again.
const SessionsFile = "sessions.json"

// Sessions keeps a run's session records in its folder. It is an
// engine.SessionStore.
type Sessions struct {
	Dir string
}

func (s Sessions) Save(recs map[string]engine.SessionRecord) error {
	b, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	return fsx.Replace(filepath.Join(s.Dir, SessionsFile), append(b, '\n'), fsx.Options{Sync: true})
}

// ReadSessions reads the session records of the run folder dir, none when
// it holds no SessionsFile.
func ReadSessions(dir string) (map[string]engine.SessionRecord, error) {
	b, err := os.ReadFile(filepath.Join(dir, SessionsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var recs map[string]engine.SessionRecord
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil, err
	}
	return recs, nil
}
