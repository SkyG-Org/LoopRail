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
