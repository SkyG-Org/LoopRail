package web2

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// Status is the operator's latest status update, as the Now strip shows
// it. Headline, Detail and each worry are the operator's Markdown, which
// the template renders.
type Status struct {
	Headline, Detail string
	Worries          []string
	// ETA is the estimate in words, counted to the render, and Basis what
	// it rests on, as plain text; Confidence is high, medium or low.
	ETA, Basis, Confidence string
	Known                  bool
	// Earlier are the earlier updates, newest first.
	Earlier []Earlier
}

// Earlier is an earlier update on one line: its headline as plain text,
// clipped, and whole as Title.
type Earlier struct {
	Line, Title string
}

// mostEarlierLine is how long an earlier update's line is.
const mostEarlierLine = 140

// status is the Now strip's status update, nil when the run has no
// operator, no update yet, or no longer goes.
func (b *builder) status(v *View) *Status {
	op := b.run.Operator
	if op == nil || op.Status == nil || v.End != "" || b.Over {
		return nil
	}
	latest := op.Status
	s := &Status{Headline: latest.Headline, Detail: latest.Detail, Worries: latest.Worries,
		Confidence: latest.Confidence, ETA: model.ETAWords(*latest, b.now), Known: latest.ETA != nil}
	if latest.ETA != nil {
		s.Basis = plain(latest.ETA.Basis)
	}
	for i := len(op.Statuses) - 1; i >= 0; i-- {
		s.Earlier = append(s.Earlier, earlier(op.Statuses[i]))
	}
	return s
}

func earlier(ev events.Operator) Earlier {
	p := plain(ev.Headline)
	return Earlier{Line: clip(p, mostEarlierLine), Title: p}
}
