package std

import "encoding/json"

// noSignal is why every signal reply is refused today.
const noSignal = "the --std protocol delivers no signal yet: send it once the protocol takes signals"

// signalReply refuses a signal reply: the run takes signals through
// engine.Signals (LRP-0044), and for a stopped run rundir.SignalStoppedRun,
// but the protocol does not hand them a signal yet.
//
// The behaviour they give it: a signal reaches only a waiting until.signal
// step; a release passes it and a failure fails it; anything else is
// refused; a signal to a stopped run is kept in the run folder and applied
// on resume, and the last one kept wins.
func (s *Std) signalReply(_ json.RawMessage, line []byte) {
	var sig struct {
		Signal  string `json:"signal"`
		Fail    bool   `json:"fail"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(line, &sig); err != nil || sig.Signal == "" {
		s.refuseReply(line, badInput("signal", `a signal is {"signal":"<step or step[index]>"}, with fail, true or false, and message, one line, when it has them`))
		return
	}
	s.refuseReply(line, notWaiting(noSignal))
}
