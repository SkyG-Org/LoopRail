package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
)

const (
	// keptRecords is how many of the run's last log records the server holds.
	keptRecords = 10
	// searchLimit is the records a search page holds when it names no limit,
	// and maxSearchLimit the most it may name.
	searchLimit    = 100
	maxSearchLimit = 1000
)

// ring is the last keptRecords records, in a fixed array that never grows.
type ring struct {
	recs [keptRecords]logs.Record
	next int
	n    int
}

func (r *ring) add(rec logs.Record) {
	r.recs[r.next] = rec
	r.next = (r.next + 1) % len(r.recs)
	r.n = min(r.n+1, len(r.recs))
}

// list is the records, oldest first, nil when there are none.
func (r *ring) list() []logs.Record {
	if r.n == 0 {
		return nil
	}
	out := make([]logs.Record, 0, r.n)
	start := (r.next - r.n + len(r.recs)) % len(r.recs)
	for i := range r.n {
		out = append(out, r.recs[(start+i)%len(r.recs)])
	}
	return out
}

// Record keeps rec among the last records the run wrote, which the snapshot
// carries, sends it to the pages as a record event, and to each search that
// follows records it matches. It never blocks: a client that falls behind is
// dropped. It makes Web a flow.RecordObserver.
func (w *Web) Record(rec logs.Record) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.records.add(rec)
	w.send(message{Type: "record", Record: &rec}, func(c *client) bool {
		return c.filter == nil || c.filter.Match(rec)
	})
}

// searchPage is what GET /token/search answers: records newest first, and
// the cursor that asks for the page after them, "" when there is none.
type searchPage struct {
	Records []logs.Record `json:"records"`
	Before  string        `json:"before"`
}

// filter is the search a request asks for: q for the text, step, source and
// kind.
func filter(q url.Values) logs.Filter {
	return logs.Filter{Text: q.Get("q"), Step: q.Get("step"), Source: q.Get("source"), Kind: q.Get("kind")}
}

// serveSearch answers one page of the run's log records that the filter
// matches, read from the run folder's logs for each request. Before the run
// folder is known, the page is empty.
func (w *Web) serveSearch(rw http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := searchLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxSearchLimit {
			respond(rw, http.StatusBadRequest, reply{Error: "limit is a number from 1 to " + strconv.Itoa(maxSearchLimit)})
			return
		}
		limit = n
	}
	w.mu.Lock()
	dir := w.run.Dir
	w.mu.Unlock()
	var page logs.Page
	if dir != "" {
		var err error
		page, err = logs.Search(dir, filter(q), q.Get("before"), limit)
		switch {
		case errors.Is(err, logs.ErrCursor):
			respond(rw, http.StatusBadRequest, reply{Error: "before is not a cursor a search gave"})
			return
		case err != nil:
			respond(rw, http.StatusInternalServerError, reply{Error: err.Error()})
			return
		}
	}
	if page.Records == nil {
		page.Records = []logs.Record{}
	}
	respond(rw, http.StatusOK, searchPage{Records: page.Records, Before: page.Before})
}

// serveSearchEvents follows the search: it sends each record the run writes
// from now on that the filter matches, as a record event, until the run is
// over or the client goes away.
func (w *Web) serveSearchEvents(rw http.ResponseWriter, r *http.Request) {
	f := filter(r.URL.Query())
	w.stream(rw, r, &f, nil)
}

// marshal is v as JSON, for an event.
func marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
