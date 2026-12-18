package scripting

import "time"

const (
	DefaultTimeout        = 2 * time.Second
	DefaultMaxSteps       = 10_000_000
	DefaultMaxOutputBytes = 1 << 20
	DefaultMaxPrintBytes  = 64 << 10

	// MaxSourceBytes bounds what Validate parses.
	MaxSourceBytes = 256 << 10
	// MaxDepth bounds how deeply the returned value may nest.
	MaxDepth = 64
)

// The names an Error of kind limit carries in Limit.
const (
	LimitTimeout = "timeout"
	LimitSteps   = "steps"
	LimitOutput  = "output"
	LimitPrints  = "prints"
)

type limits struct {
	timeout        time.Duration
	maxSteps       uint64
	maxOutputBytes int
	maxPrintBytes  int
	// onPrint, when set, receives each line the script prints within the
	// print limit, as it prints it. It is a pointer so limits stays
	// comparable.
	onPrint *func(string)
}

// Option changes one limit of a run. A zero or negative value removes that
// limit.
type Option func(*limits)

func WithTimeout(d time.Duration) Option {
	return func(l *limits) { l.timeout = d }
}

func WithMaxSteps(n uint64) Option {
	return func(l *limits) { l.maxSteps = n }
}

func WithMaxOutputBytes(n int) Option {
	return func(l *limits) { l.maxOutputBytes = n }
}

func WithMaxPrintBytes(n int) Option {
	return func(l *limits) { l.maxPrintBytes = n }
}

// WithPrints hands f each line the script prints within the print limit, as
// it prints it, so a caller sees what a run that fails printed too. Result
// still holds the lines of a run that passes.
func WithPrints(f func(line string)) Option {
	return func(l *limits) {
		l.onPrint = nil
		if f != nil {
			l.onPrint = &f
		}
	}
}

func limitsFor(opts []Option) limits {
	l := limits{
		timeout:        DefaultTimeout,
		maxSteps:       DefaultMaxSteps,
		maxOutputBytes: DefaultMaxOutputBytes,
		maxPrintBytes:  DefaultMaxPrintBytes,
	}
	for _, o := range opts {
		if o != nil {
			o(&l)
		}
	}
	return l
}
