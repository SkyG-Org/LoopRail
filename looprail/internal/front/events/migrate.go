package events

import (
	"slices"
	"strconv"
)

// Migrate is the migrate event: the offer to update a looprail of an older
// spec major, and every file the run would load, to the spec this looprail
// reads, before anything runs.
type Migrate struct {
	Event string `json:"event"`
	// File is the looprail the run was started on.
	File string `json:"file"`
	// From is the spec version File declares, To the one it would be
	// updated to.
	From  string        `json:"from_version"`
	To    string        `json:"to_version"`
	Files []MigrateFile `json:"files"`
}

// MigrateFile is one file the run would load, and what updating it does.
type MigrateFile struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	// Step is the step that runs the file, empty for the file the run was
	// started on.
	Step      string `json:"step,omitempty"`
	Automatic int    `json:"automatic"`
	ByHand    int    `json:"by_hand"`
	// Diff is the unified diff of the automatic steps.
	Diff     string `json:"diff,omitempty"`
	Tracked  bool   `json:"tracked"`
	Dirty    bool   `json:"dirty"`
	Backup   string `json:"backup,omitempty"`
	Writable bool   `json:"writable"`
	// Places are the places left by hand.
	Places []MigratePlace `json:"places,omitempty"`
}

// MigratePlace is one place of a file left by hand.
type MigratePlace struct {
	// Fix is the fix id of the guide's step, Text that step's text.
	Fix   string `json:"fix"`
	Text  string `json:"text"`
	Field string `json:"field,omitempty"`
	Line  int    `json:"line,omitempty"`
}

// MigrateReply is the migrate reply: a person's answer to a migrate event.
type MigrateReply struct {
	ReplyMeta
	Migrate *MigrateChoice `json:"migrate"`
}

// MigrateChoice is what a migrate reply holds.
type MigrateChoice struct {
	// Update is true to update the files, false to cancel the run.
	Update bool `json:"update"`
}

// The actions of a migrate event, as MigrateAction names them.
const (
	MigrateUpdate = "update"
	MigrateDiff   = "diff"
	MigrateCancel = "cancel"
)

// MigrateAction is one choice a migrate event offers: its id, the key the
// text prompt and the terminal UI take for it, and its label.
type MigrateAction struct {
	ID    string
	Key   string
	Label string
}

// Counts is the line of counts of the file, as 14 automatic, 0 by hand.
func (f MigrateFile) Counts() string {
	return strconv.Itoa(f.Automatic) + " automatic, " + strconv.Itoa(f.ByHand) + " by hand"
}

// ByHand says a step of any file is left by hand, so the run cannot start
// once the files are updated.
func (m *Migrate) ByHand() bool {
	return slices.ContainsFunc(m.Files, func(f MigrateFile) bool { return f.ByHand > 0 || len(f.Places) > 0 })
}

// Actions are the choices the event offers, in the order every front end
// shows them: update, show the diff, cancel.
func (m *Migrate) Actions() []MigrateAction {
	update := "update the files and start the run"
	if m.ByHand() {
		update = "update what is automatic and stop"
	}
	return []MigrateAction{
		{ID: MigrateUpdate, Key: "u", Label: update},
		{ID: MigrateDiff, Key: "d", Label: "show the diff"},
		{ID: MigrateCancel, Key: "c", Label: "cancel"},
	}
}
