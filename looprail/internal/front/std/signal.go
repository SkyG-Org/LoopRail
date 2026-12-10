package std

import "encoding/json"

// noSignal is why every signal reply is refused today.
const noSignal = "no step takes a signal yet: wait steps (LRP-0044, draft) are not implemented"

// signalReply refuses a signal reply, since no step takes one yet: wait
// steps (LRP-0041 and LRP-0044, drafts) are not implemented.
//
// The planned behaviour: a signal reaches only a waiting until.signal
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
