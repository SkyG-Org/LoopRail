package engine

import "time"

// Wait is a wait step waiting on its condition (LRP-0041): its step and
// for_each item, its description, the condition, as spec.UntilFile,
// spec.UntilCommand, spec.UntilSignal or spec.UntilAPI, and when it began
// to wait, with what a person needs to tell a healthy wait from a stuck
// one. A wait asks nobody, and nothing answers it.
type Wait struct {
	Step        string
	Item        *int
	Description string
	Until       string
	Since       time.Time

	// Attempt is the attempt under way, from 1, of Attempts, the step's
	// retries and its first attempt.
	Attempt, Attempts int
	// Timeout is the step's, as written, "" for none, and TimeoutAt when
	// the attempt's runs out: nil with none, and while in RetryAt.
	Timeout   string
	TimeoutAt *time.Time
	// RetryAt is set while the step is in its retry_delay: when its next
	// attempt starts to wait. It waits on nothing until then.
	RetryAt *time.Time

	// Signal says a wait on until.signal takes a signal now: it waits, and
	// is in a run that signals reach.
	Signal bool
	// Command is the command of until.command that runs now, rendered, its
	// hidden values masked, "" between two.
	Command string
	// API is the requests of until.api in the attempt under way.
	API *WaitAPI
}

// WaitAPI is what the requests of a wait on until.api met in the attempt
// under way: how many were sent, the status of the last answer, 0 before
// any, the requests in a row that got no answer, of the most the step
// rides out, and when the next is sent, nil while one is under way.
type WaitAPI struct {
	Requests      int        `json:"requests" jsonschema:"how many requests the attempt under way sent"`
	Status        int        `json:"status,omitempty" jsonschema:"the status code of the last answer; absent before the first"`
	Unanswered    int        `json:"unanswered" jsonschema:"how many requests in a row got no answer"`
	MaxUnanswered int        `json:"max_unanswered" jsonschema:"how many requests in a row may get no answer before the step fails: its max_unanswered"`
	NextAt        *time.Time `json:"next_at,omitempty" jsonschema:"when the next request is sent; absent while one is under way"`
}

// Clone is a copy of w that changes to w leave alone.
func (w Wait) Clone() Wait {
	if w.API != nil {
		api := *w.API
		w.API = &api
	}
	return w
}

// WaitShown is a wait a front end shows: Update shows it anew as w, and
// End ends it. End is called once, and Update never after it.
type WaitShown struct {
	Update func(w Wait)
	End    func()
}

// WaitShower is an Attention that shows a wait step's wait apart from its
// questions, as waiting and not as a question for a person: ShowWait shows
// w until the End of what it returns.
type WaitShower interface {
	ShowWait(w Wait) WaitShown
}

// ShowWait shows w through a when a shows waits, and returns what updates
// and ends it.
func ShowWait(a Attention, w Wait) WaitShown {
	if ws, ok := a.(WaitShower); ok {
		return ws.ShowWait(w)
	}
	return WaitShown{Update: func(Wait) {}, End: func() {}}
}

// ShowWait passes a unit's wait on, so a unit's Attention shows waits as
// the run's does.
func (a *proposing) ShowWait(w Wait) WaitShown {
	return ShowWait(a.Attention, w)
}
