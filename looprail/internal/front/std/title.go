package std

import (
	"encoding/json"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// titleState is the run's titles: the operator's last one and a person's,
// which wins while it stands, and the function that keeps a person's, nil
// while the run takes none.
type titleState struct {
	mu     sync.Mutex
	op     string
	person string
	set    func(title string) error
}

// SetTitler takes the function that keeps the title a person gives the
// run, or nil once the run takes none. It makes Std a flow.TitleFront.
func (s *Std) SetTitler(set func(title string) error) {
	s.title.mu.Lock()
	s.title.set = set
	s.title.mu.Unlock()
}

// PersonTitle takes the title a person gave the run, "" once none stands,
// and the run event shows it in place of the operator's. It makes Std a
// flow.TitleFront.
func (s *Std) PersonTitle(title string) {
	s.title.mu.Lock()
	defer s.title.mu.Unlock()
	s.title.person = title
	s.showTitle()
}

// operatorTitle takes the title the operator set, which the run event
// shows while no person's stands.
func (s *Std) operatorTitle(title string) {
	s.title.mu.Lock()
	defer s.title.mu.Unlock()
	s.title.op = title
	s.showTitle()
}

// showTitle puts the title in force on the run event. s.title.mu must be
// held.
func (s *Std) showTitle() {
	title, by := s.title.person, events.TitleByPerson
	if title == "" {
		title, by = s.title.op, events.TitleByOperator
	}
	if title == "" {
		by = ""
	}
	s.changeRun(func(r *events.Run) { r.Title, r.TitleBy = title, by })
}

// titleReply keeps the title a person gives the run.
func (s *Std) titleReply(raw json.RawMessage, line []byte) {
	var title string
	if err := json.Unmarshal(raw, &title); err != nil {
		s.refuseReply(line, badInput("title", "title is a string: the run's title, or empty to clear it"))
		return
	}
	s.title.mu.Lock()
	set := s.title.set
	s.title.mu.Unlock()
	if set == nil {
		s.refuseReply(line, notWaiting("the run takes no title now"))
		return
	}
	if err := set(title); err != nil {
		s.refuseReply(line, refused(err.Error()))
	}
}
