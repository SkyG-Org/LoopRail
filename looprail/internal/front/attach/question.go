package attach

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// OptionsOf is a question's options as its question event holds them.
// protocol/events imports nothing under run/, so the conversions from the
// engine's types live here, for replay and for front/std.
func OptionsOf(in []engine.Option) []events.Option {
	var out []events.Option
	for _, o := range in {
		out = append(out, events.Option(o))
	}
	return out
}

// AttachmentsOf is a question's attachments as its question event holds
// them.
func AttachmentsOf(in []engine.Attachment) []events.Attachment {
	var out []events.Attachment
	for _, a := range in {
		out = append(out, events.Attachment(a))
	}
	return out
}

// ProposalOf is the operator's proposal as a question event holds it.
func ProposalOf(p *engine.Proposal) *events.Proposal {
	if p == nil {
		return nil
	}
	out := events.Proposal(*p)
	return &out
}
