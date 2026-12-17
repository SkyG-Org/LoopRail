package userconfig

import (
	"fmt"
	"strconv"
	"time"
)

// GenSection is the table of the Gen view's settings, which a run reads as
// it starts, as it reads features.gen, and the process that serves the
// page as it starts.
const GenSection = "gen"

// The keys of the Gen view's settings.
const (
	KeyReportAfterUpdates = GenSection + ".report_after_updates"
	KeyReportEveryMinutes = GenSection + ".report_every_minutes"
	KeyMaxReports         = GenSection + ".max_reports"
	KeyRedrawEveryMinutes = GenSection + ".redraw_every_minutes"
	KeyBatchSeconds       = GenSection + ".batch_seconds"
	KeyAgentReportMinutes = GenSection + ".agent_report_minutes"
	KeyQuietOKMinutes     = GenSection + ".quiet_ok_minutes"
)

// Gen is the Gen view's settings: when the operator's report turns are
// due, how many a run takes, how soon a report may change the picture,
// how long a live agent step may stay quiet, and
// how long the page batches the live steps' activity.
type Gen struct {
	// ReportAfterUpdates makes a report turn due after that many updates
	// since the last report turn started, and ReportEvery after that long;
	// zero turns that trigger off.
	ReportAfterUpdates int           `json:"report_after_updates"`
	ReportEvery        time.Duration `json:"report_every"`
	// MaxReports is the most report turns a run takes, the one as it ends
	// left out.
	MaxReports int `json:"max_reports"`
	// AgentReport makes a report turn due when a live agent step wrote a
	// thought or a message since the last report turn started, at most
	// once that long; zero turns that trigger off.
	AgentReport time.Duration `json:"agent_report"`
	// QuietOK is how long a live agent step may write no record before the
	// page asks a person to look and a report turn is due, unless a report
	// says otherwise for that step.
	QuietOK time.Duration `json:"quiet_ok"`
	// RedrawEvery is how long after a report that changed the picture the
	// next change is held; zero for no limit.
	RedrawEvery time.Duration `json:"redraw_every"`
	// Batch is how long the page collects the live steps' activity before
	// it sends it.
	Batch time.Duration `json:"batch"`
}

// The defaults of the Gen view's settings.
const (
	DefaultReportAfterUpdates = 5
	DefaultReportEveryMinutes = 5
	DefaultMaxReports         = 60
	DefaultRedrawEveryMinutes = 3
	DefaultBatchSeconds       = 2
	DefaultAgentReportMinutes = 2
	DefaultQuietOKMinutes     = 5
	MostQuietOKMinutes        = 15
	MostBatchSeconds          = 10
)

// DefaultGen is the Gen view's settings with nothing set.
func DefaultGen() Gen {
	return Gen{ReportAfterUpdates: DefaultReportAfterUpdates, ReportEvery: DefaultReportEveryMinutes * time.Minute,
		MaxReports: DefaultMaxReports, RedrawEvery: DefaultRedrawEveryMinutes * time.Minute, Batch: DefaultBatchSeconds * time.Second,
		AgentReport: DefaultAgentReportMinutes * time.Minute, QuietOK: DefaultQuietOKMinutes * time.Minute}
}

func genKeys() []Key {
	return []Key{
		{Name: KeyReportAfterUpdates, Type: Int, Default: strconv.Itoa(DefaultReportAfterUpdates), check: atLeast(0),
			Doc: "With features.gen, the operator's next report is due after this many steps passed, failed, were retried or sent back, or requests opened or closed, since its last; 0 turns this off."},
		{Name: KeyReportEveryMinutes, Type: Int, Default: strconv.Itoa(DefaultReportEveryMinutes), check: atLeast(0),
			Doc: "With features.gen, the operator's next report is due this many minutes after its last; 0 turns this off."},
		{Name: KeyMaxReports, Type: Int, Default: strconv.Itoa(DefaultMaxReports), check: atLeast(0),
			Doc: "With features.gen, the most report turns the operator takes in a run, beside the one as it ends; a turn that ends with unchanged counts."},
		{Name: KeyRedrawEveryMinutes, Type: Int, Default: strconv.Itoa(DefaultRedrawEveryMinutes), check: atLeast(0),
			Doc: "With features.gen, how many minutes after a report that changed the Gen view's picture the next change of it is held; a report inside that time keeps the picture and may change the rest; 0 for no limit."},
		{Name: KeyBatchSeconds, Type: Int, Default: strconv.Itoa(DefaultBatchSeconds), check: between(1, MostBatchSeconds),
			Doc: "With features.gen, how many seconds, 1 to 10, the Gen view collects the live steps' lines and counts before it sends them together."},
		{Name: KeyAgentReportMinutes, Type: Int, Default: strconv.Itoa(DefaultAgentReportMinutes), check: atLeast(0),
			Doc: "With features.gen, the operator's next report is due when a live agent step wrote a thought or a message since its last, at most once this many minutes; 0 turns this off."},
		{Name: KeyQuietOKMinutes, Type: Int, Default: strconv.Itoa(DefaultQuietOKMinutes), check: between(1, MostQuietOKMinutes),
			Doc: "With features.gen, how many minutes, 1 to 15, a live agent step may write nothing before the Gen view asks a person to look and the operator's next report is due; a report's agent.quiet_ok overrides it for that step."},
	}
}

func atLeast(least int64) func(any) error {
	return func(v any) error {
		if v.(int64) < least {
			return fmt.Errorf("%d is not a whole number of at least %d", v, least)
		}
		return nil
	}
}

func between(least, most int64) func(any) error {
	return func(v any) error {
		if n := v.(int64); n < least || n > most {
			return fmt.Errorf("%d is not a whole number from %d to %d", n, least, most)
		}
		return nil
	}
}

// Gen is the Gen view's settings the file holds, each at its default where
// it holds none. A nil file holds none.
func (f *File) Gen() Gen {
	g := DefaultGen()
	if f == nil {
		return g
	}
	num := func(key string) (int, bool) {
		v, _, ok := f.Value(key)
		n, isInt := v.(int64)
		return int(n), ok && isInt
	}
	if n, ok := num(KeyReportAfterUpdates); ok {
		g.ReportAfterUpdates = n
	}
	if n, ok := num(KeyReportEveryMinutes); ok {
		g.ReportEvery = time.Duration(n) * time.Minute
	}
	if n, ok := num(KeyMaxReports); ok {
		g.MaxReports = n
	}
	if n, ok := num(KeyRedrawEveryMinutes); ok {
		g.RedrawEvery = time.Duration(n) * time.Minute
	}
	if n, ok := num(KeyAgentReportMinutes); ok {
		g.AgentReport = time.Duration(n) * time.Minute
	}
	if n, ok := num(KeyQuietOKMinutes); ok {
		g.QuietOK = time.Duration(n) * time.Minute
	}
	if n, ok := num(KeyBatchSeconds); ok {
		g.Batch = time.Duration(n) * time.Second
	}
	return g
}
