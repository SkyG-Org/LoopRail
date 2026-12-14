package engine

import protocol "github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"

// The types the run sends front ends as they are: each is declared once,
// in the --std protocol, so a field added to one reaches every front end.
type (
	Tokens           = protocol.Tokens
	Changes          = protocol.Changes
	Files            = protocol.Files
	Option           = protocol.Option
	Attachment       = protocol.Attachment
	Proposal         = protocol.Proposal
	CommandAsk       = protocol.CommandAsk
	Failure          = protocol.Failure
	OperatorResponse = protocol.OperatorResponse
	Recommendation   = protocol.Recommendation
	FixProposal      = protocol.FixProposal
	AccessRequest    = protocol.AccessRequest
	ETA              = protocol.ETA
)
