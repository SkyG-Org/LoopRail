package events

import (
	"slices"
	"strconv"
	"strings"
)

// Migrate is the migrate event: the offer to update a looprail of an older
// spec major, and every file the run would load, to the spec this looprail
// reads, before anything runs.
type Migrate struct {
	Event string `json:"event"`
	// File is the looprail the run was started on.
	File string `json:"file"`
	// From is the oldest spec version among the files to update, To the
	// one they would be updated to.
	From  string        `json:"from_version"`
	To    string        `json:"to_version"`
	Files []MigrateFile `json:"files"`
	// Warnings are the files the run loads that the update does not make
	// load: those it leaves as they are, and those that still fail once
	// updated. A file of Files may have one.
	Warnings []MigrateWarning `json:"warnings,omitempty"`
}

// The kinds of a MigrateWarning.
const (
	// WarnNewer is a file of a spec above the one the files go to, which no
	// migrator takes back.
	WarnNewer = "newer"
	// WarnFailed is a file that could not be read or planned.
	WarnFailed = "failed"
	// WarnDoesNotLoad is a file the update rewrites that still does not
	// load once updated.
	WarnDoesNotLoad = "does_not_load"
)

// MigrateWarning is a file the run loads that will not load once the files
// are updated, and why.
type MigrateWarning struct {
	Path string `json:"path"`
	// Step is the step that runs the file, empty for the file the run was
	// started on.
	Step string `json:"step,omitempty"`
	Kind string `json:"kind"`
	// Version is the spec version the file declares, when it was read.
	Version string `json:"version,omitempty"`
	// Messages are why: the reason of a newer or failed file, each load
	// error of one that does not load.
	Messages []string `json:"messages"`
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
	Diff string `json:"diff,omitempty"`
	// Tracked, Dirty, Backup and Writable are what writing the file meets.
	// They are nil and empty when the run will not write the files.
	Tracked  *bool  `json:"tracked,omitempty"`
	Dirty    *bool  `json:"dirty,omitempty"`
	Backup   string `json:"backup,omitempty"`
	Writable *bool  `json:"writable,omitempty"`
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

// Uncommitted says git tracks the file and it has changes git has not
// committed, as far as the event says.
func (f MigrateFile) Uncommitted() bool {
	return f.Tracked != nil && *f.Tracked && f.Dirty != nil && *f.Dirty
}

// Unwritable says the file was found not to be writable. A file the event
// says nothing of is not.
func (f MigrateFile) Unwritable() bool {
	return f.Writable != nil && !*f.Writable
}

// Line is the line a front end shows for the warning, as the text offer
// of looprail validate words it: the file, the step that runs it, and why.
// A file that does not load has Listed under it.
func (w MigrateWarning) Line() string {
	by := StepSuffix(w.Step)
	why := strings.Join(w.Messages, "; ")
	switch w.Kind {
	case WarnNewer:
		return w.Path + " is spec " + w.Version + by + ", " + why
	case WarnFailed:
		return w.Path + by + " cannot be updated: " + why
	}
	return w.Path + by + " does not load once updated:"
}

// StepSuffix is what follows a file's path to name the step that runs it, as
// " (run by step build)", or empty with no step.
func StepSuffix(step string) string {
	if step == "" {
		return ""
	}
	return " (run by step " + step + ")"
}

// Listed are the lines a front end shows under Line: each load error of a
// file that does not load, and none for another warning.
func (w MigrateWarning) Listed() []string {
	if w.Kind != WarnDoesNotLoad {
		return nil
	}
	return w.Messages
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

// migrateDocs are the fields of the migrate event, which the error of a run
// of an older spec major holds as its migrate field too.
var migrateDocs = map[string]Doc{
	"event":        {Type: "string", What: "Always migrate."},
	"file":         {Type: "string", What: "The looprail the run was started on."},
	"from_version": {Type: "string", What: "The oldest spec version among the files to update."},
	"to_version":   {Type: "string", What: "The spec version the files would be updated to."},

	"files":           {Type: "array", What: "One entry per file the run would load, the looprail first."},
	"files.path":      {Type: "string", What: "The file's path."},
	"files.version":   {Type: "string", What: "The spec version the file declares."},
	"files.step":      {Type: "string", What: "The step that runs the file, as its path such as code/review. Absent for the looprail the run was started on."},
	"files.automatic": {Type: "integer", What: "The count of the file's automatic steps, which updating it writes."},
	"files.by_hand":   {Type: "integer", What: "The count of the file's steps left by hand, which updating it leaves untouched."},
	"files.diff":      {Type: "string", What: "The unified diff of the automatic steps. Absent when none changes the file."},
	"files.tracked":   {Type: "boolean", What: "True when git tracks the file. Absent when the run will not write the files."},
	"files.dirty":     {Type: "boolean", What: "True when the file has changes git has not committed. Absent when the run will not write the files."},
	"files.backup":    {Type: "string", What: "The path of the copy the file would get before it is written. Absent when it would get none, or when the run will not write the files."},
	"files.writable":  {Type: "boolean", What: "True when the file can be written. Absent when the run will not write the files."},

	"files.places":       {Type: "array", What: "One entry per place of the file left by hand."},
	"files.places.fix":   {Type: "string", What: "The fix id of the guide's step."},
	"files.places.text":  {Type: "string", What: "The text of the guide's step."},
	"files.places.field": {Type: "string", What: "The field of the place."},
	"files.places.line":  {Type: "integer", What: "The line of the place in the file."},

	"warnings":          {Type: "array", What: "One entry per file the run loads that will still not load once updated. A file the update leaves as it is is not in files. Absent when there is none."},
	"warnings.path":     {Type: "string", What: "The file's path."},
	"warnings.step":     {Type: "string", What: "The step that runs the file, as its path such as code/review. Absent for the looprail the run was started on."},
	"warnings.kind":     {Type: "string", What: "newer: above the spec the files go to, which no migrator takes back; failed: could not be read or planned; does_not_load: rewritten, and still fails to load."},
	"warnings.version":  {Type: "string", What: "The spec version the file declares. Absent when it could not be read."},
	"warnings.messages": {Type: "array", What: "Why: the reason of a newer or failed file, each load error of a file that does not load."},
}

func init() {
	register(entry{
		order: 7, name: "migrate", direction: DirEvent,
		summary: "Before the confirm event, the inputs event and anything that runs, when the looprail, or a looprail it runs, declares an older spec major.",
		details: []string{
			"Only for a new run a person starts with --web or the terminal UI, or with --std when the program driving it passes --offer-migrate.",
			"Never with plain --std, with --detach or --yes, for a run an MCP server starts, or for one that continues from a checkpoint: such a run fails before any step with an error event of error older spec.",
			"That error's migrate field holds this event.",
			"The run waits for the migrate reply: false cancels the run, and update true writes the automatic steps of every file and sends the migrated event.",
			"The run then goes on to the confirmation with --web or the terminal UI, or to the inputs event or the first step with --std, or, when a step is left by hand, ends, naming each place.",
			"An update that fails gets an error event naming the reply, and the run waits again.",
		},
		example: Migrate{Event: "migrate", File: "looprail.toml", From: "0.9.0", To: "1.0.0",
			Files: []MigrateFile{
				{Path: "looprail.toml", Version: "0.9.0", Automatic: 14,
					Diff:    "--- looprail.toml\n+++ looprail.toml\n@@ -1 +1 @@\n-spec_version = \"0.9.0\"\n+spec_version = \"1.0.0\"\n",
					Tracked: new(true), Dirty: new(false), Writable: new(true)},
				{Path: "review.toml", Version: "0.9.0", Step: "code/review", Automatic: 6, ByHand: 1,
					Diff:    "--- review.toml\n+++ review.toml\n@@ -1 +1 @@\n-spec_version = \"0.9.0\"\n+spec_version = \"1.0.0\"\n",
					Tracked: new(false), Dirty: new(false), Backup: "review.toml.bak", Writable: new(true),
					Places: []MigratePlace{{Fix: "llm-removed-provider", Text: "Replace an llm row of a removed provider with a harness and a model.", Field: "agents.reviewer.llm[0].provider", Line: 12}}},
			},
			Warnings: []MigrateWarning{
				{Path: "deploy.toml", Step: "ship", Kind: WarnNewer, Version: "2.0.0", Messages: []string{"above 1.0.0: no migrator takes a file back"}},
			},
		},
		fields: migrateDocs,
	})
	register(entry{
		order: 3, name: "migrate", direction: DirReply, key: "migrate",
		summary: "Answers a migrate event: update true updates the files, false cancels the run before any step.",
		example: MigrateReply{Migrate: &MigrateChoice{Update: true}},
		fields: map[string]Doc{
			"migrate":        {Type: "object", What: "The answer."},
			"migrate.update": {Type: "boolean", What: "True updates the files, false cancels the run."},
		},
	})
}
