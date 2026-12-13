package std

import (
	"encoding/json"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// signalState is the function that sends a signal reply's signal to the
// run, its engine.Signals' Send, nil while the run takes none.
type signalState struct {
	mu   sync.Mutex
	send func(target string, fail bool, message string) engine.SignalAnswer
}

// SetSignals takes the function that sends a signal to the run's wait
// steps on until.signal (LRP-0044), or nil once the run takes none.
func (s *Std) SetSignals(send func(target string, fail bool, message string) engine.SignalAnswer) {
	s.signals.mu.Lock()
	s.signals.send = send
	s.signals.mu.Unlock()
}

// signalReply sends a signal reply's signal to the run, and answers with
// the signal event when the run took it or kept it, not waiting when it
// came before its step waits, and refused for any other refusal.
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
	s.signals.mu.Lock()
	send := s.signals.send
	s.signals.mu.Unlock()
	a := engine.EarlySignal("the run takes no signal yet: send it again once its steps have started")
	if send != nil {
		a = send(sig.Signal, sig.Fail, sig.Message)
	}
	switch {
	case a.Outcome != engine.SignalRefused:
		// The run took it, so it names a step.
		place, _ := engine.ParseSignal(sig.Signal, sig.Fail, sig.Message)
		s.emit(events.Signal{Event: "signal", Signal: place.Place(), Outcome: string(a.Outcome), Reply: replyID(line)})
	case a.Early:
		s.refuseReply(line, notWaiting(a.Reason))
	default:
		s.refuseReply(line, refused(a.Reason))
	}
}
