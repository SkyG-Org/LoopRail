package cli

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// ownerKillAfter is how long the process running a run has to end it after
// a kill from another process, before that process is killed itself, as the
// supervisor gives a child after SIGINT.
const ownerKillAfter = 10 * time.Second

// ownerNote is what status --web says beside the controls of a run another
// process runs.
const ownerNote = "Kill asks the process running the run to end it at once. " +
	"One that has not ended 10 s later is killed itself, and its step processes may then outlive it."

// offerControl gives the page of status --web the pause state of the run in
// dir, and its controls while a looprail process holds the run's folder.
func offerControl(w *web.Web, dir string, st rundir.State) {
	w.Paused(st.Pause)
	if _, err := rundir.Owner(dir); err != nil || st.Exit != nil {
		w.SetControl(nil)
		return
	}
	w.SetControlNote(func(action string) error { return controlOwner(dir, action) }, ownerNote)
}

// controlOwner asks the process running the run in dir to take action. A
// kill it does not take in ownerKillAfter kills that process.
func controlOwner(dir, action string) error {
	st, err := rundir.Read(dir)
	if err != nil {
		return err
	}
	switch {
	case action == rundir.ActionPause && st.Pause != "":
		return errors.New("the run is already paused")
	case action == rundir.ActionResume && st.Pause == "":
		return errors.New("the run is not paused")
	}
	pid, err := rundir.Owner(dir)
	if err != nil {
		return err
	}
	if err := sendControl(dir, action); err != nil {
		return err
	}
	if action == rundir.ActionKill {
		time.AfterFunc(ownerKillAfter, func() {
			if now, err := rundir.Owner(dir); err == nil && now == pid {
				rundir.KillOwner(dir)
			}
		})
	}
	return nil
}

// sendControl hands action to the process running the run in dir: a
// runner takes it from the run's replies, as a control reply; a run in its
// front end's process, through rundir.Control.
func sendControl(dir, action string) error {
	if !rundir.RunnerRuns(dir) {
		return rundir.Control(dir, action)
	}
	line, err := json.Marshal(events.ControlReply{ReplyMeta: events.ReplyMeta{ID: attach.NewID()}, Control: action})
	if err != nil {
		return err
	}
	return rundir.AppendReply(dir, controlMode, line)
}

// controlMode is the mode the control replies of status --web name.
const controlMode = "web"
