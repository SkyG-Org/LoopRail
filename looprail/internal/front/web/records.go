package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

const (
	// keptRecords is how many of the run's last log records the server holds.
	keptRecords = 10
	// searchLimit is the records a search page holds when it names no limit,
	// and maxSearchLimit the most it may name.
	searchLimit    = 100
	maxSearchLimit = 1000
)

// record is a log record as the server sends it: the record's keys and its
// id, which names it on every route.
type record struct {
	logs.Record
	ID string `json:"id"`
}

func withID(rec logs.Record) record {
	return record{Record: rec, ID: logs.ID(rec)}
}

func withIDs(recs []logs.Record) []record {
	out := make([]record, 0, len(recs))
	for _, rec := range recs {
		out = append(out, withID(rec))
	}
	return out
}

// ring is the last keptRecords records, in a fixed array that never grows.
type ring struct {
	recs [keptRecords]record
	next int
	n    int
}

func (r *ring) add(rec record) {
	r.recs[r.next] = rec
	r.next = (r.next + 1) % len(r.recs)
	r.n = min(r.n+1, len(r.recs))
}

// list is the records, oldest first, nil when there are none.
func (r *ring) list() []record {
	if r.n == 0 {
		return nil
	}
	out := make([]record, 0, r.n)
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
	sent := withID(rec)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.records.add(sent)
	w.send(message{Type: "record", Record: &sent}, func(c *client) bool {
		return c.filter == nil || c.filter.Match(rec)
	})
}

// searchPage is what GET /token/search answers: records newest first, the
// ids that ask for the pages older and newer than them, "" when there is
// none, and the count of matches when it was asked for.
type searchPage struct {
	Records []record `json:"records"`
	Before  string   `json:"before"`
	After   string   `json:"after"`
	Count   *int     `json:"count,omitempty"`
	Capped  *bool    `json:"capped,omitempty"`
}

// filter is the search a request asks for: q for the text, step, item, loop,
// and source and kind, each one value or several split by commas, all but
// them after a leading !.
func filter(q url.Values) (logs.Filter, error) {
	f := logs.Filter{Text: q.Get("q"), Step: q.Get("step"), Source: oneOf(q.Get("source")), Kind: oneOf(q.Get("kind"))}
	var err error
	if f.Item, err = number(q, "item"); err != nil {
		return f, err
	}
	f.Loop, err = number(q, "loop")
	return f, err
}

func oneOf(s string) logs.OneOf {
	var o logs.OneOf
	s, o.Not = strings.CutPrefix(s, "!")
	for v := range strings.SplitSeq(s, ",") {
		if v != "" {
			o.Values = append(o.Values, v)
		}
	}
	return o
}

// number is the parameter name as a number, nil when it is not given.
func number(q url.Values, name string) (*int, error) {
	s := q.Get(name)
	if s == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil, fmt.Errorf("%s is a number", name)
	}
	return &n, nil
}

// query is the search a request to /token/search asks for.
func query(q url.Values) (logs.Query, error) {
	f, err := filter(q)
	if err != nil {
		return logs.Query{}, err
	}
	sq := logs.Query{Filter: f, Before: q.Get("before"), After: q.Get("after"), Around: q.Get("around"), Limit: searchLimit}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxSearchLimit {
			return logs.Query{}, fmt.Errorf("limit is a number from 1 to %d", maxSearchLimit)
		}
		sq.Limit = n
	}
	count, err := number(q, "count")
	if err != nil {
		return logs.Query{}, err
	}
	sq.Count = count != nil && *count != 0
	return sq, sq.Check()
}

// serveSearch answers one page of the run's log records that the filter
// matches, read from the run folder's logs for each request. Before the run
// folder is known, the page is empty.
func (w *Web) serveSearch(rw http.ResponseWriter, r *http.Request) {
	sq, err := query(r.URL.Query())
	if err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: err.Error()})
		return
	}
	w.mu.Lock()
	dir := w.run.Dir
	w.mu.Unlock()
	var page logs.Page
	if dir != "" {
		if page, err = logs.Search(dir, sq); err != nil {
			respond(rw, http.StatusInternalServerError, reply{Error: err.Error()})
			return
		}
	}
	answer := searchPage{Records: withIDs(page.Records), Before: page.Before, After: page.After}
	if sq.Count {
		answer.Count, answer.Capped = &page.Count, &page.Capped
	}
	respond(rw, http.StatusOK, answer)
}

// serveSearchEvents follows the search: it sends each record the run writes
// from now on that the filter matches, as a record event, until the run is
// over or the client goes away.
func (w *Web) serveSearchEvents(rw http.ResponseWriter, r *http.Request) {
	f, err := filter(r.URL.Query())
	if err != nil {
		respond(rw, http.StatusBadRequest, reply{Error: err.Error()})
		return
	}
	w.stream(rw, r, &f, nil)
}

// marshal is v as JSON, for an event.
func marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
