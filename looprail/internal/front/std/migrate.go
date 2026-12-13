package std

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// migrateKey names the migrate reply, which only a run whose front end
// asked for the offer to update its files takes.
const migrateKey = "migrate"

// migrateState is where a migrate reply goes while Migrate waits for one,
// nil otherwise.
type migrateState struct {
	mu sync.Mutex
	ch chan migrateGiven
}

// migrateGiven is the choice of a migrate reply, and the reply's id.
type migrateGiven struct {
	choice events.MigrateChoice
	reply  string
}

// Migrate sends the migrate event ev and waits for a migrate reply: one
// that cancels gives events.ErrDeclined, and one that updates is tried, and
// each error it has is sent as an error naming the reply, until try finds
// none.
func (s *Std) Migrate(ctx context.Context, ev events.Migrate, try func(events.MigrateChoice) []events.Error) error {
	ch := make(chan migrateGiven, 1)
	s.migrate.mu.Lock()
	s.migrate.ch = ch
	s.migrate.mu.Unlock()
	defer func() {
		s.migrate.mu.Lock()
		s.migrate.ch = nil
		s.migrate.mu.Unlock()
	}()
	s.emit(ev)
	for {
		select {
		case given := <-ch:
			if !given.choice.Update {
				return events.ErrDeclined
			}
			errs := try(given.choice)
			if len(errs) == 0 {
				return nil
			}
			for _, e := range errs {
				e.Reply = given.reply
				s.refuse(e)
			}
		case <-ctx.Done():
			return ctx.Err()
		case <-s.eof:
			return errors.New("stdin closed before the offer to update the files was answered")
		}
	}
}

// Migrated sends the migrated event ev, what an update of the files wrote.
func (s *Std) Migrated(ev events.Migrated) {
	ev.Event = "migrated"
	s.emit(ev)
}

// OlderSpec sends the error of a run that cannot start on a looprail of an
// older spec major, since nobody was offered to update its files: message
// says why and how to update them, and ev what updating them would do.
func (s *Std) OlderSpec(message string, ev events.Migrate) {
	s.refuse(events.Error{Error: events.OlderSpec, Message: message, Migrate: &ev})
}

// migrateReply hands the choice of a migrate reply to Migrate.
func (s *Std) migrateReply(raw json.RawMessage, line []byte) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var choice events.MigrateChoice
	if err := dec.Decode(&choice); err != nil {
		s.refuseReply(line, badInput(migrateKey, "migrate is an object with update"))
		return
	}
	s.migrate.mu.Lock()
	ch := s.migrate.ch
	s.migrate.mu.Unlock()
	if ch == nil {
		s.refuseReply(line, notWaiting("no offer to update the files is open"))
		return
	}
	select {
	case ch <- migrateGiven{choice: choice, reply: replyID(line)}:
	default:
		s.refuseReply(line, notWaiting("the offer to update the files is already answered"))
	}
}
